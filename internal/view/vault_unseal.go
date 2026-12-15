// SPDX-License-Identifier: Apache-2.0
// Modified for k9+; see NOTICE.
package view

import (
	"context"
	"fmt"
	"strings"
	"time"

	"github.com/derailed/k9s/internal/client"
	"github.com/derailed/k9s/internal/model"
	vault "github.com/derailed/k9s/internal/vaultunseal"
	"github.com/derailed/k9s/internal/view/cmd"
	"github.com/derailed/tcell/v2"
	"github.com/derailed/tview"
	"k8s.io/apimachinery/pkg/labels"
)

const (
	vaultCommand  = "vault-unseal"
	vaultSelect   = "Select a Vault StatefulSet or one of its Pods with a known UID"
	vaultReadOnly = "Read-only mode prevents unsealing"
	vaultStale    = "Destination changed. Reopen the runbook."
)

type vaultStage int

const (
	vaultChecking vaultStage = iota
	vaultReview
	vaultEntry
	vaultWorking
	vaultDone
)

type vaultView struct {
	*tview.Box
	app             *App
	runner          *vault.Runner
	selection       vault.Selection
	context         string
	revision        uint64
	plan            *vault.Plan
	plain, active   bool
	stage           vaultStage
	offset, visible int
	details         bool
	line, lastLine  int
	note            string
	cancel          context.CancelFunc
	expiry          *time.Timer
	generation      uint64
	fields          *vaultFields
	capture         func(*tcell.EventKey) *tcell.EventKey
}

func vaultAvailability(t *SelectedResourceTarget, a *App) string {
	if a.Config.IsReadOnly() {
		return vaultReadOnly
	}
	if t.Err() != nil || t.UID == "" || t.Namespace == "" || t.GVR.String() != client.PodGVR.String() && t.GVR.String() != client.StsGVR.String() {
		return vaultSelect
	}
	return ""
}

func (c *Command) vaultRunbook(line string) {
	if strings.TrimSpace(line) != vaultCommand {
		c.app.Flash().Warn("Use :vault-unseal without arguments. Only enter shares in the masked fields.")
		return
	}
	owner, ok := c.app.Content.Top().(actionOwner)
	if !ok {
		c.app.Flash().Warn(vaultSelect)
		return
	}
	t := actionTarget(owner, c.app.Config.ActiveContextName())
	c.app.openVault(&t)
}

func (a *App) openVault(t *SelectedResourceTarget) {
	if reason := vaultAvailability(t, a); reason != "" {
		a.Flash().Warn(reason)
		return
	}
	if a.Conn() == nil || a.Conn().Config() == nil || t.Context != a.Config.ActiveContextName() {
		a.Flash().Warn(vaultStale)
		return
	}
	cfg, err := a.Conn().Config().Snapshot(t.Context).RESTConfig()
	if err != nil {
		a.Flash().Warn("Kubernetes configuration unavailable")
		return
	}
	runner, err := vault.New(cfg)
	if err != nil {
		a.Flash().Warn(err.Error())
		return
	}
	v := &vaultView{Box: tview.NewBox(), app: a, runner: runner, context: t.Context, revision: a.Config.DestinationRevision(),
		selection: vault.Selection{Name: t.Name, Namespace: t.Namespace, UID: t.UID, FromPod: t.GVR.String() == client.PodGVR.String()}}
	if err = a.inject(v, false); err != nil {
		a.Flash().Warn("Cannot open unseal runbook")
	}
}

func (*vaultView) Name() string                           { return "Vault unseal" }
func (*vaultView) CompactWorkspace() bool                 { return true }
func (*vaultView) SetCommand(*cmd.Interpreter)            {}
func (*vaultView) SetFilter(string, bool)                 {}
func (*vaultView) SetLabelSelector(labels.Selector, bool) {}
func (*vaultView) InCmdMode() bool                        { return false }
func (*vaultView) ExclusiveInput() bool                   { return true }
func (*vaultView) Hints() model.MenuHints {
	return model.MenuHints{
		{Mnemonic: "F2", Description: "Full target", Priority: 1, Visible: true},
		{Mnemonic: "esc", Description: "Cancel / back", Priority: 2, Visible: true},
	}
}
func (*vaultView) ExtraHints() map[string]string { return nil }
func (*vaultView) Init(context.Context) error    { return nil }

func (v *vaultView) Start() {
	if v.active {
		return
	}
	v.active = true
	// Own every key before application shortcuts, plugins, prompts or command
	// history can see it. No editable tview control ever holds a share.
	v.capture = v.app.GetInputCapture()
	v.app.SetInputCapture(v.key)
	v.refreshVault()
}
func (v *vaultView) Stop() {
	if !v.active {
		return
	}
	v.active = false
	v.generation++
	if v.cancel != nil {
		v.cancel()
	}
	v.erase()
	v.app.SetInputCapture(v.capture)
	v.capture = nil
}
func (v *vaultView) current() bool {
	return v.active && v.revision == v.app.Config.DestinationRevision() && v.context == v.app.Config.ActiveContextName() && !v.app.Config.IsReadOnly()
}
func (v *vaultView) begin(timeout time.Duration) (ctx context.Context, generation uint64) {
	if v.cancel != nil {
		v.cancel()
	}
	v.generation++
	ctx, cancel := context.WithTimeout(v.app.sessionContext(), timeout)
	v.cancel = cancel
	return ctx, v.generation
}
func (v *vaultView) refreshVault() {
	if !v.current() {
		v.note = vaultStale
		return
	}
	v.erase()
	v.stage, v.plan, v.note, v.offset = vaultChecking, nil, "Checking Pod identity and seal status...", 0
	ctx, gen := v.begin(90 * time.Second)
	plain := v.plain
	go func() {
		plan, err := v.runner.Inspect(ctx, v.selection, plain)
		v.app.QueueUpdateDraw(func() {
			if !v.active || gen != v.generation {
				return
			}
			v.cancel()
			v.stage = vaultReview
			switch {
			case !v.current():
				v.note = vaultStale
			case err != nil:
				v.note = err.Error()
			default:
				v.plan = plan
				if plan.Pending() == 0 {
					v.note = "No eligible sealed Pods. No shares needed."
				} else {
					v.note = "Check the destination, server image and Pod list before entering shares."
				}
			}
		})
	}()
}

func (v *vaultView) startRun() {
	if !v.current() {
		v.erase()
		v.stage = vaultDone
		v.note = vaultStale
		return
	}
	if v.stage != vaultEntry || v.fields == nil || v.plan == nil || v.plan.Pending() == 0 {
		return
	}
	keys := &vault.Keys{}
	for i := range v.plan.Threshold {
		field := &v.fields.lines[i]
		if err := keys.Add(field.data[:field.n], v.plan.Threshold); err != nil {
			keys.Clear()
			v.fields.index = i
			v.note = fmt.Sprintf("Share %d · %s", i+1, err.Error())
			return
		}
	}
	v.erase()
	v.stage, v.note = vaultWorking, "Verifying each Pod. Esc stops further submissions."
	ctx, gen := v.begin(5 * time.Minute)
	plan := *v.plan
	plan.Nodes = append([]vault.Node(nil), v.plan.Nodes...)
	go v.execute(ctx, gen, &plan, keys)
}

func (v *vaultView) execute(ctx context.Context, gen uint64, plan *vault.Plan, keys *vault.Keys) {
	current := func() bool {
		ready := make(chan bool, 1)
		v.app.QueueUpdate(func() { ready <- v.generation == gen && v.current() && v.app.Content.Top() == v })
		select {
		case <-ctx.Done():
			return false
		case ok := <-ready:
			return ok
		}
	}
	// Wait for each redraw so late updates cannot rewind
	// the per-Pod receipt, or resurrect a canceled screen.
	update := func(node vault.Node) {
		done := make(chan struct{})
		v.app.QueueUpdateDraw(func() {
			defer close(done)
			if gen != v.generation || v.stage != vaultWorking {
				return
			}
			for i := range v.plan.Nodes {
				if v.plan.Nodes[i].UID == node.UID {
					v.plan.Nodes[i] = node
					v.offset = max(0, i-max(1, v.visible)+1)
					break
				}
			}
		})
		select {
		case <-done:
		case <-ctx.Done():
		}
	}
	err := v.runner.Run(ctx, plan, keys, current, update)
	v.app.QueueUpdateDraw(func() {
		if !v.active || gen != v.generation {
			return
		}
		v.cancel()
		v.stage, v.plan = vaultDone, plan
		v.note = "Finished. Shares cleared. Check the result for each Pod."
		if err != nil {
			v.note = "Stopped · " + err.Error() + ". Recheck before retrying."
		}
	})
}

func (v *vaultView) erase() {
	if v.expiry != nil {
		v.expiry.Stop()
		v.expiry = nil
	}
	if v.fields != nil {
		*v.fields = vaultFields{}
		v.fields = nil
	}
}

func (v *vaultView) enterShares() {
	if !v.current() || v.plan == nil || v.plan.Pending() == 0 {
		return
	}
	v.stage, v.fields = vaultEntry, &vaultFields{}
	v.note = "Use distinct shares from this Vault only. No send until F9."
	form := v.fields
	v.expiry = time.AfterFunc(3*time.Minute, func() {
		v.app.QueueUpdateDraw(func() {
			if v.fields != form {
				return
			}
			v.erase()
			v.stage, v.note = vaultReview, "Entry expired. Shares cleared."
		})
	})
}
