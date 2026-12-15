// SPDX-License-Identifier: Apache-2.0
// Modified for k9+; see NOTICE.
package vaultunseal

import (
	"context"
	"errors"
	"fmt"
	"strconv"
	"strings"
	"time"

	appsv1 "k8s.io/api/apps/v1"
	corev1 "k8s.io/api/core/v1"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
	"k8s.io/apimachinery/pkg/types"
	"k8s.io/client-go/kubernetes"
)

const (
	MaxPods      = 32
	StateSealed  = "Sealed"
	StateOpen    = "Unsealed"
	StateSkip    = "Skipped"
	StateBusy    = "Submitting"
	StateHalt    = "Stopped"
	StateBlocked = "Blocked"
)

var (
	errIdentity    = errors.New("Pod changed or unavailable")
	errController  = errors.New("StatefulSet changed or unavailable")
	errStatus      = errors.New("Vault status unavailable")
	errDestination = errors.New("destination changed or run canceled")
)

type Selection struct {
	Namespace, Name string
	UID             types.UID
	FromPod         bool
}
type Node struct {
	Name        string
	UID         types.UID
	State, Note string
	Progress    int
}
type Plan struct {
	generation                         int64
	stillCurrent                       func() bool
	Namespace, Name, Image, ServerName string
	UID                                types.UID
	Plain                              bool
	Threshold, Total                   int
	ClusterID                          string
	Nodes                              []Node
}

func (p *Plan) Pending() int {
	count := 0
	for i := range p.Nodes {
		if p.Nodes[i].State == StateSealed {
			count++
		}
	}
	return count
}

type exchange func(context.Context, *Plan, *Node, []byte) (status, error)

type Runner struct {
	client     kubernetes.Interface
	call       exchange
	serverName string
}

func (r *Runner) Inspect(ctx context.Context, selection Selection, plain bool) (*Plan, error) {
	if selection.Namespace == "" || selection.UID == "" || selection.Name == "" {
		return nil, errIdentity
	}
	set, err := r.resolveSet(ctx, selection)
	if err != nil {
		return nil, err
	}
	serverName := r.serverName
	if serverName == "" {
		serverName = set.Name + "." + set.Namespace + ".svc"
	}
	p := &Plan{Name: set.Name, UID: set.UID, Namespace: set.Namespace,
		generation: set.Generation, Plain: plain, ServerName: serverName, Image: vaultImage(set.Spec.Template.Spec.Containers)}
	if p.Image == "" {
		return nil, errors.New("select a StatefulSet with a Vault server container")
	}
	start := int32(0)
	if set.Spec.Ordinals != nil {
		start = set.Spec.Ordinals.Start
	}
	selectedFound := !selection.FromPod
	for i := range *set.Spec.Replicas {
		if err := ctx.Err(); err != nil {
			return nil, errDestination
		}
		name := p.Name + "-" + strconv.Itoa(int(start+i))
		node := Node{Name: name}
		if selection.FromPod && selection.Name == name {
			selectedFound = true
			node.UID = selection.UID
		}
		if err := r.inspectPod(ctx, p, &node); err != nil {
			if selection.Name == name && errors.Is(err, errIdentity) {
				return nil, err
			}
			node.State, node.Note = StateBlocked, err.Error()
		}
		p.Nodes = append(p.Nodes, node)
	}
	if !selectedFound {
		return nil, errIdentity
	}
	return p, nil
}

func (r *Runner) resolveSet(ctx context.Context, sel Selection) (*appsv1.StatefulSet, error) {
	name, uid := sel.Name, sel.UID
	if sel.FromPod {
		pod, err := r.client.CoreV1().Pods(sel.Namespace).Get(ctx, sel.Name, metav1.GetOptions{})
		if err != nil || pod.UID != uid || pod.DeletionTimestamp != nil {
			return nil, errIdentity
		}
		owner := metav1.GetControllerOf(pod)
		if owner == nil || owner.APIVersion != "apps/v1" || owner.Kind != "StatefulSet" || owner.UID == "" {
			return nil, errors.New("select a Vault StatefulSet or one of its Pods")
		}
		name, uid = owner.Name, owner.UID
	}
	set, err := r.client.AppsV1().StatefulSets(sel.Namespace).Get(ctx, name, metav1.GetOptions{})
	if err != nil || set.UID != uid || set.DeletionTimestamp != nil {
		return nil, errController
	}
	if set.Spec.Replicas == nil || *set.Spec.Replicas < 1 || *set.Spec.Replicas > MaxPods {
		return nil, fmt.Errorf("select a StatefulSet with 1 to %d replicas", MaxPods)
	}
	return set, nil
}

func vaultImage(containers []corev1.Container) string {
	for i := range containers {
		c := &containers[i]
		repo := c.Image[strings.LastIndex(c.Image, "/")+1:]
		repo, _, _ = strings.Cut(repo, "@")
		repo, _, _ = strings.Cut(repo, ":")
		if c.Name == "vault" || repo == "vault" || repo == "vault-enterprise" {
			return c.Image
		}
	}
	return ""
}

func (r *Runner) verifyPod(ctx context.Context, p *Plan, n *Node) error {
	pod, err := r.client.CoreV1().Pods(p.Namespace).Get(ctx, n.Name, metav1.GetOptions{})
	if err != nil || pod.UID == "" || n.UID != "" && pod.UID != n.UID || pod.DeletionTimestamp != nil {
		return errIdentity
	}
	o := metav1.GetControllerOf(pod)
	if o == nil || o.UID != p.UID || o.Name != p.Name || o.APIVersion != "apps/v1" || o.Kind != "StatefulSet" || vaultImage(pod.Spec.Containers) != p.Image {
		return errIdentity
	}
	if pod.Status.Phase != corev1.PodRunning {
		return errors.New("Pod is not running")
	}
	n.UID = pod.UID
	return nil
}

func (r *Runner) inspectPod(parent context.Context, p *Plan, n *Node) error {
	ctx, cancel := context.WithTimeout(parent, 12*time.Second)
	defer cancel()
	if err := r.verifyPod(ctx, p, n); err != nil {
		return err
	}
	s, err := r.call(ctx, p, n, nil)
	if err != nil {
		return err
	}
	if err := s.validate(); err != nil {
		return err
	}
	if p.Threshold == 0 {
		p.Threshold, p.Total = s.T, s.N
	}
	if !p.matches(&s) {
		return errors.New("seal configuration differs")
	}
	if s.ClusterID != "" {
		p.ClusterID = s.ClusterID
	}
	n.Progress = s.Progress
	switch {
	case !*s.Sealed:
		n.State, n.Note = StateSkip, "Already unsealed"
	case s.Progress != 0:
		return errors.New("partial unseal in progress")
	default:
		n.State, n.Note = StateSealed, "Ready"
	}
	return nil
}

type status struct {
	Type           string
	Initialized    *bool
	Sealed         *bool
	T, N, Progress int
	Nonce          string
	Migration      bool
	Recovery       bool   `json:"recovery_seal"`
	ClusterID      string `json:"cluster_id"`
}

func (s *status) validate() error {
	if s.Sealed == nil || s.Initialized == nil {
		return errStatus
	}
	if !*s.Initialized {
		return errors.New("not initialized")
	}
	if s.Type != "shamir" || s.Migration || s.Recovery {
		return errors.New("requires Shamir unseal")
	}
	if s.T < 1 || s.T > MaxShares || s.N < s.T || s.Progress < 0 || s.Progress >= s.T {
		return errors.New("unsupported seal threshold or progress")
	}
	return nil
}
func (p *Plan) matches(s *status) bool {
	return s.T == p.Threshold && s.N == p.Total && (s.ClusterID == "" || p.ClusterID == "" || s.ClusterID == p.ClusterID)
}
