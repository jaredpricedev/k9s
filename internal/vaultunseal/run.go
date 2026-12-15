// SPDX-License-Identifier: Apache-2.0
// Modified for k9+; see NOTICE.
package vaultunseal

import (
	"context"
	"errors"
	"time"

	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
)

var (
	errProgress = errors.New("unseal progress changed")
	errResult   = errors.New("result unknown, recheck status")
)

// Run takes ownership of keys. Complete one verified Pod before sending
// anything to another. Never reset someone else's progress or replay a PUT.
func (r *Runner) Run(ctx context.Context, p *Plan, k *Keys, current func() bool, report func(Node)) error {
	if k == nil {
		return errors.New("shares required")
	}
	defer k.Clear()
	if p == nil || p.UID == "" || p.Pending() == 0 || !k.valid(p.Threshold) {
		return errors.New("review the targets and required shares")
	}
	p.stillCurrent = current
	for i := range p.Nodes {
		n := &p.Nodes[i]
		if n.State != StateSealed {
			continue
		}
		if err := r.unseal(ctx, p, n, k, current, report); err != nil {
			n.State, n.Note = StateHalt, err.Error()
			report(*n)
			return err
		}
	}
	return nil
}

func (r *Runner) check(ctx context.Context, p *Plan, n *Node, current func() bool) error {
	if ctx.Err() != nil || !current() {
		return errDestination
	}
	set, err := r.client.AppsV1().StatefulSets(p.Namespace).Get(ctx, p.Name, metav1.GetOptions{})
	if err != nil || set.UID != p.UID || set.Generation != p.generation || set.DeletionTimestamp != nil || set.Spec.Replicas == nil ||
		int(*set.Spec.Replicas) != len(p.Nodes) || vaultImage(set.Spec.Template.Spec.Containers) != p.Image {
		return errController
	}
	if n.UID == "" {
		return errIdentity
	}
	return r.verifyPod(ctx, p, n)
}

func (r *Runner) read(ctx context.Context, p *Plan, n *Node) (status, error) {
	s, err := r.call(ctx, p, n, nil)
	if err != nil {
		return s, err
	}
	if err := s.validate(); err != nil {
		return s, err
	}
	if !p.matches(&s) {
		return s, errProgress
	}
	return s, nil
}

func (r *Runner) unseal(ctx context.Context, p *Plan, n *Node, k *Keys, current func() bool, report func(Node)) error {
	ctx, cancel := context.WithTimeout(ctx, 90*time.Second)
	defer cancel()
	nonce := ""
	for i := range k.count {
		if err := r.check(ctx, p, n, current); err != nil {
			return err
		}
		before, err := r.read(ctx, p, n)
		if err != nil {
			return err
		}
		if !*before.Sealed {
			if before.ClusterID != "" {
				p.ClusterID = before.ClusterID
			}
			n.State, n.Note = StateSkip, "Already unsealed"
			report(*n)
			return nil
		}
		if before.Progress != i || nonce != "" && nonce != before.Nonce {
			return errProgress
		}
		if ctx.Err() != nil || !current() {
			return errDestination
		}
		n.State, n.Note = StateBusy, "Waiting for Vault"
		report(*n)
		if ctx.Err() != nil || !current() {
			return errDestination
		}
		after, err := r.call(ctx, p, n, k.shares[i][:k.sizes[i]])
		if err != nil {
			return err
		}
		if after.Sealed == nil || !p.matches(&after) {
			return errResult
		}
		if !*after.Sealed {
			return r.confirm(ctx, p, n, current, report)
		}
		if after.Progress != i+1 || nonce != "" && after.Nonce != nonce {
			return errProgress
		}
		nonce = after.Nonce
		n.Progress, n.Note = after.Progress, "Share accepted"
		report(*n)
	}
	return errResult
}

func (r *Runner) confirm(ctx context.Context, p *Plan, n *Node, current func() bool, report func(Node)) error {
	if err := r.check(ctx, p, n, current); err != nil {
		return err
	}
	s, err := r.read(ctx, p, n)
	if err != nil || *s.Sealed {
		return errResult
	}
	if s.ClusterID != "" {
		p.ClusterID = s.ClusterID
	}
	n.State, n.Note, n.Progress = StateOpen, "Verified", p.Threshold
	report(*n)
	return nil
}
