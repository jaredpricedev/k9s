// SPDX-License-Identifier: Apache-2.0
// Modified for k9+; see NOTICE.
package view

import (
	"encoding/base64"
	"encoding/pem"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/derailed/k9s/internal/client"
	"github.com/derailed/k9s/internal/workspace"
	"github.com/stretchr/testify/require"
	corev1 "k8s.io/api/core/v1"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
	"k8s.io/apimachinery/pkg/apis/meta/v1/unstructured"
	"k8s.io/apimachinery/pkg/runtime"
	"k8s.io/client-go/dynamic/fake"
	kubefake "k8s.io/client-go/kubernetes/fake"
)

const glanceTypeKey = "type"
const glanceFixtureNS = "store"
const glanceStatusKey = "status"
const secretDataKey = "data"
const glanceFixtureUID = "cart-uid"

func TestGlanceCertificateContainsOnlyPublicMetadata(t *testing.T) {
	server := httptest.NewTLSServer(nil)
	defer server.Close()
	cert := server.Certificate()
	encoded := base64.StdEncoding.EncodeToString(pem.EncodeToMemory(&pem.Block{Type: "CERTIFICATE", Bytes: cert.Raw}))
	data := map[string]any{"tls.crt": encoded, "tls.key": "DO-NOT-PRINT"}
	secret := &unstructured.Unstructured{Object: map[string]any{glanceTypeKey: "kubernetes.io/tls", secretDataKey: data}}
	view := func() string { return strings.Join(glanceTLS(secret, cert.NotAfter.Add(time.Hour)), " ") }
	require.Contains(t, view(), "EXPIRED")
	require.Contains(t, view(), "Not after")
	require.NotContains(t, view(), encoded)
	require.NotContains(t, view(), data["tls.key"])
	data["tls.crt"] = "corrupt-data"
	require.NotContains(t, view(), data["tls.crt"])
	secret.Object[glanceTypeKey] = "Opaque"
	require.Contains(t, view(), "hidden")
}

func TestGlanceScopesEventsByUID(t *testing.T) {
	pod := &unstructured.Unstructured{}
	pod.SetAPIVersion("v1")
	pod.SetKind("Pod")
	pod.SetName("cart")
	pod.SetNamespace(glanceFixtureNS)
	pod.SetUID(glanceFixtureUID)
	k := kubefake.NewSimpleClientset(
		&corev1.Event{ObjectMeta: metav1.ObjectMeta{Name: "first", Namespace: glanceFixtureNS},
			InvolvedObject: corev1.ObjectReference{UID: glanceFixtureUID}, Message: "current event"},
		&corev1.Event{ObjectMeta: metav1.ObjectMeta{Name: "second", Namespace: glanceFixtureNS},
			InvolvedObject: corev1.ObjectReference{UID: "previous"}, Message: "previous event"},
	)
	conn := inspectionConnection{dynamic: fake.NewSimpleDynamicClient(runtime.NewScheme(), pod), typed: k}
	target := SelectedResourceTarget{GVR: client.PodGVR, Namespace: pod.GetNamespace(), Name: pod.GetName(), UID: pod.GetUID()}
	_, lines := glanceSnapshot(t.Context(), conn, &target)
	require.Contains(t, strings.Join(lines, " "), "current event")
	require.NotContains(t, strings.Join(lines, " "), "previous event")
	target.UID = "other-pod-uid"
	_, lines = glanceSnapshot(t.Context(), conn, &target)
	require.NotContains(t, strings.Join(lines, " "), "current event")
	require.Len(t, k.Actions(), 1)
}

func TestGlancePodsPrioritizesMissingReadiness(t *testing.T) {
	a, b := &unstructured.Unstructured{}, &unstructured.Unstructured{}
	a.SetName("ready-pod")
	b.SetName("failing-pod")
	require.NoError(t, unstructured.SetNestedSlice(a.Object, []any{map[string]any{glanceTypeKey: glanceReady, glanceStatusKey: string(corev1.ConditionTrue)}}, glanceStatusKey, "conditions"))
	lines := glancePods([]*unstructured.Unstructured{a, b}, "")
	require.Contains(t, lines[0], "1/2")
	require.Contains(t, lines[1], b.GetName())
}

func TestBoardCoverageAndCommandPacks(t *testing.T) {
	scope := workspace.Scope{Name: "checkout", Namespaces: []string{glanceFixtureNS}}
	snap := workspace.Snapshot{ObservedAt: time.Now()}
	check := func(state string) { main, _ := appSummary(&scope, &snap); require.Contains(t, main, state) }
	check("Unknown")
	snap.Coverage = []workspace.Coverage{{State: dailyWorkspaceCoverageComplete}}
	check("Empty")
	snap.Resources = []workspace.Resource{{}}
	check("No findings")
	snap.Findings = []workspace.Finding{{Reason: "backoff"}}
	check("Attention")
	snap.Coverage = append(snap.Coverage, workspace.Coverage{State: historyCoverageDenied})
	check("Partial")

	target := SelectedResourceTarget{GVR: client.PodGVR, Namespace: glanceFixtureNS, Name: "cart"}
	require.Empty(t, commandPacks(nil, &target))
	target.UID = glanceFixtureUID
	packs := commandPacks(nil, &target)
	require.Len(t, packs, 2)
	for i := range packs {
		p := &packs[i]
		require.True(t, p.RequiresSelection)
		require.Contains(t, p.SearchTerms[0], "--namespace "+glanceFixtureNS)
		require.Contains(t, p.SearchTerms[0], "--tail=")
	}
	target.GVR = client.SecGVR
	require.Empty(t, commandPacks(nil, &target))
}

func TestGlanceContainerSummary(t *testing.T) {
	pod := &corev1.Pod{Status: corev1.PodStatus{ContainerStatuses: []corev1.ContainerStatus{
		{Name: "sidecar-a", Ready: true},
		{Name: "sidecar-b", Ready: true},
		{Name: "cart-main", RestartCount: 7,
			State:                corev1.ContainerState{Waiting: &corev1.ContainerStateWaiting{Reason: testWorkspaceCrashLoopReason}},
			LastTerminationState: corev1.ContainerState{Terminated: &corev1.ContainerStateTerminated{Reason: responsiveOOMReason}}},
	}}}
	raw, err := runtime.DefaultUnstructuredConverter.ToUnstructured(pod)
	require.NoError(t, err)
	obj := &unstructured.Unstructured{Object: raw}
	lines := containerSummary(obj)
	require.Len(t, lines, 2)
	require.Contains(t, lines[0], "cart-main")
	require.Contains(t, lines[0], "7 restarts")
	require.Contains(t, lines[0], "Last exit OOMKilled")
}
