// SPDX-License-Identifier: Apache-2.0
// Modified for k9+; see NOTICE.
package vaultunseal

import (
	"bytes"
	"context"
	"encoding/base64"
	"encoding/hex"
	"fmt"
	"testing"

	"github.com/stretchr/testify/require"
	appsv1 "k8s.io/api/apps/v1"
	corev1 "k8s.io/api/core/v1"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
	"k8s.io/apimachinery/pkg/runtime"
	"k8s.io/apimachinery/pkg/types"
	"k8s.io/client-go/kubernetes/fake"
	"k8s.io/utils/ptr"
)

const testNamespace = "vault-test"

func testKey(i byte) []byte { return bytes.Repeat([]byte{i}, 33) }
func testKeys(t *testing.T) *Keys {
	t.Helper()
	k := new(Keys)
	for i := byte(1); i <= 3; i++ {
		require.NoError(t, k.Add([]byte(base64.StdEncoding.EncodeToString(testKey(i))), 3))
	}
	return k
}
func TestShareValidation(t *testing.T) {
	keys := testKeys(t)
	require.ErrorContains(t, keys.Add([]byte(hex.EncodeToString(testKey(2))), 3), "duplicate")
	require.Error(t, keys.Add(bytes.Repeat([]byte{'0'}, 64), 3))
	require.Error(t, keys.Add([]byte("invalid"), 3))
	require.Error(t, keys.Add(bytes.Repeat([]byte{'!'}, 66), 3))
	require.Equal(t, "[masked]", fmt.Sprintf("%#v", keys))
	keys.Clear()
	require.Equal(t, Keys{}, *keys)
	require.NoError(t, keys.Add(bytes.Repeat([]byte{'0'}, 64), 1))
}

type simulation struct {
	runner   *Runner
	selected Selection
	statuses map[string]*status
	writes   []string
}

func setupVault(t *testing.T) *simulation {
	t.Helper()
	containers := []corev1.Container{{Name: "vault", Image: "hashicorp/vault:1.20.4"}}
	set := &appsv1.StatefulSet{ObjectMeta: metav1.ObjectMeta{Name: "vault", Namespace: testNamespace, UID: "owner", Generation: 6},
		Spec: appsv1.StatefulSetSpec{Replicas: ptr.To(int32(3)), Template: corev1.PodTemplateSpec{Spec: corev1.PodSpec{Containers: containers}}}}
	resources := []runtime.Object{set}
	f := &simulation{statuses: make(map[string]*status), selected: Selection{Namespace: testNamespace, Name: "vault-0", UID: "pod-0", FromPod: true}}
	for i := range 3 {
		name := fmt.Sprintf("vault-%d", i)
		pod := &corev1.Pod{ObjectMeta: metav1.ObjectMeta{Namespace: testNamespace, Name: name, UID: types.UID(fmt.Sprintf("pod-%d", i)),
			OwnerReferences: []metav1.OwnerReference{{APIVersion: "apps/v1", Kind: "StatefulSet", Name: set.Name, UID: set.UID, Controller: ptr.To(true)}}},
			Spec: corev1.PodSpec{Containers: containers}, Status: corev1.PodStatus{Phase: corev1.PodRunning}}
		resources = append(resources, pod)
		f.statuses[name] = &status{Type: "shamir", Initialized: ptr.To(true), Sealed: ptr.To(true), T: 3, N: 5}
	}
	f.runner = &Runner{client: fake.NewClientset(resources...), call: f.send}
	return f
}
func (f *simulation) send(_ context.Context, _ *Plan, n *Node, key []byte) (status, error) {
	s := f.statuses[n.Name]
	if len(key) > 0 {
		f.writes = append(f.writes, fmt.Sprintf("%s/%d", n.Name, key[0]))
		s.Progress++
		s.Nonce = "first"
		if s.Progress == s.T {
			s.Progress = 0
			s.Sealed = ptr.To(false)
			s.ClusterID = "test-cluster"
		}
	}
	return *s, nil
}
func (f *simulation) inspect(t *testing.T) *Plan {
	t.Helper()
	p, err := f.runner.Inspect(t.Context(), f.selected, false)
	require.NoError(t, err)
	require.Empty(t, f.writes)
	return p
}
func TestUnsealOnlyReviewedSealedPods(t *testing.T) {
	f := setupVault(t)
	f.statuses["vault-1"].Sealed = ptr.To(false)
	p := f.inspect(t)
	require.Equal(t, 2, p.Pending())
	require.Equal(t, "vault.vault-test.svc", p.ServerName)
	require.Equal(t, StateSkip, p.Nodes[1].State)
	keys := testKeys(t)
	var observed []int
	err := f.runner.Run(t.Context(), p, keys, func() bool { return true }, func(n Node) {
		if n.Note == "Share accepted" {
			observed = append(observed, n.Progress)
		}
	})
	require.NoError(t, err)
	require.Equal(t, []string{"vault-0/1", "vault-0/2", "vault-0/3", "vault-2/1", "vault-2/2", "vault-2/3"}, f.writes)
	require.Equal(t, []int{1, 2, 1, 2}, observed)
	require.Equal(t, 0, p.Pending())
	require.Equal(t, StateOpen, p.Nodes[2].State)
	require.Equal(t, Keys{}, *keys)
}

func TestVaultPreflightExcludesUnsafeTargets(t *testing.T) {
	f := setupVault(t)
	f.statuses["vault-0"].Progress = 1
	f.statuses["vault-1"].Type = "awskms"
	f.statuses["vault-2"].Initialized = ptr.To(false)
	p := f.inspect(t)
	require.Zero(t, p.Pending())
	require.Contains(t, p.Nodes[0].Note, "partial")
	require.Contains(t, p.Nodes[1].Note, "Shamir")
	require.Contains(t, p.Nodes[2].Note, "initialized")
	f.selected.UID = "not-captured"
	_, err := f.runner.Inspect(t.Context(), f.selected, false)
	require.ErrorIs(t, err, errIdentity)
}

func TestUnsealStopsOnChanges(t *testing.T) {
	for _, kind := range []string{"pod", "owner", "threshold", "progress", "context", "cancel", "uncertain"} {
		t.Run(kind, func(t *testing.T) {
			f := setupVault(t)
			p := f.inspect(t)
			ctx, cancel := context.WithCancel(t.Context())
			defer cancel()
			active := true
			report := func(n Node) {
				if n.State != StateBusy {
					return
				}
				if kind == "cancel" {
					cancel()
				}
				if kind == "context" {
					active = false
				}
			}
			switch kind {
			case "pod":
				pods := f.runner.client.CoreV1().Pods(testNamespace)
				pod, err := pods.Get(ctx, "vault-0", metav1.GetOptions{})
				require.NoError(t, err)
				pod.UID = "new-pod"
				_, err = pods.Update(ctx, pod, metav1.UpdateOptions{})
				require.NoError(t, err)
			case "owner":
				sets := f.runner.client.AppsV1().StatefulSets(testNamespace)
				set, err := sets.Get(ctx, p.Name, metav1.GetOptions{})
				require.NoError(t, err)
				set.Generation++
				_, err = sets.Update(ctx, set, metav1.UpdateOptions{})
				require.NoError(t, err)
			case "threshold":
				f.statuses["vault-0"].T = 2
			case "progress":
				f.statuses["vault-0"].Progress = 1
			case "uncertain":
				f.runner.call = func(ctx context.Context, p *Plan, n *Node, share []byte) (status, error) {
					s, err := f.send(ctx, p, n, share)
					if len(share) > 0 {
						return status{}, errResult
					}
					return s, err
				}
			}
			keys := testKeys(t)
			require.Error(t, f.runner.Run(ctx, p, keys, func() bool { return active }, report))
			require.Equal(t, Keys{}, *keys)
			if kind == "uncertain" {
				require.Len(t, f.writes, 1)
			} else {
				require.Empty(t, f.writes)
			}
			require.Equal(t, StateHalt, p.Nodes[0].State)
			require.Equal(t, StateSealed, p.Nodes[1].State)
		})
	}
}
