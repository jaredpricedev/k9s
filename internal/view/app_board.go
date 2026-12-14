// SPDX-License-Identifier: Apache-2.0
// Modified for k9+; see NOTICE.
package view

import (
	"context"
	"fmt"
	"strings"
	"time"

	"github.com/derailed/k9s/internal/model"
	"github.com/derailed/k9s/internal/ui"
	"github.com/derailed/k9s/internal/workspace"
	"github.com/derailed/tcell/v2"
	"github.com/derailed/tview"
)

const workspaceVerb = "workspace"

type appBoard struct {
	*Picker
	app         *App
	scopes      []workspace.Scope
	generation  uint64
	cancel      context.CancelFunc
	contextName string
	revision    uint64
}

func (a *App) openAppBoard() {
	v := &appBoard{Picker: NewPicker(), app: a, contextName: a.Config.ActiveContextName(), revision: a.Config.DestinationRevision()}
	if err := a.inject(v, false); err != nil {
		a.Flash().Err(err)
	}
}

func (*appBoard) CompactWorkspace() bool { return true }
func (*appBoard) Name() string           { return "Applications" }
func (*appBoard) Hints() model.MenuHints {
	return model.MenuHints{
		{Mnemonic: "enter", Description: "Findings", Visible: true},
		{Mnemonic: "n", Description: "Track app", Visible: true},
		{Mnemonic: "r", Description: "Refresh", Visible: true},
		{Mnemonic: "Esc", Description: dailyWorkspaceBackLabel, Visible: true},
	}
}

func (v *appBoard) Init(ctx context.Context) error {
	if err := v.Picker.Init(ctx); err != nil {
		return err
	}
	v.SetTitle(" APPLICATIONS   ·   " + tview.Escape(v.contextName) + " ")
	v.SetBorderPadding(2, 1, 1, 1)
	v.ShowSecondaryText(true)
	v.SetHighlightFullLine(true)
	v.SetSecondaryTextColor(v.app.Styles.Semantic().Muted.Color())
	v.SetSelectedFunc(func(i int, _ string, _ string, _ rune) { v.open(i) })
	v.SetInputCapture(func(e *tcell.EventKey) *tcell.EventKey {
		switch {
		case e.Key() == tcell.KeyEscape:
			return v.app.PrevCmd(e)
		case e.Rune() == 'r':
			v.refresh()
		case e.Rune() == 'n':
			v.add()
		default:
			return e
		}
		return nil
	})
	return nil
}

func (v *appBoard) Draw(s tcell.Screen) {
	v.List.Draw(s)
	x, y, w, _ := v.GetRect()
	if w < 12 {
		return
	}
	tview.Print(s, "[::b]Enter Findings   n Track app   r Refresh   Esc Back", x+2, y+1, w-4, tview.AlignLeft, v.app.Styles.Semantic().Focus.Color())
}

func (v *appBoard) current() bool {
	return v.app.Content.Top() == v && v.contextName == v.app.Config.ActiveContextName() && v.revision == v.app.Config.DestinationRevision()
}
func (v *appBoard) Start() { v.refresh() }
func (v *appBoard) Stop() {
	v.generation++
	if v.cancel != nil {
		v.cancel()
		v.cancel = nil
	}
}

func (v *appBoard) add() {
	if !v.current() {
		return
	}
	store, err := workspace.LoadStore(dailyWorkspacePath())
	if err != nil {
		v.app.Flash().Err(err)
		return
	}
	w := newDailyWorkspace(v.app, store, dailyWorkspaceScopesMode, "")
	if err := v.app.inject(w, false); err != nil {
		v.app.Flash().Err(err)
		return
	}
	w.scopeForm(false)
}

func (v *appBoard) open(i int) {
	if !v.current() {
		return
	}
	if len(v.scopes) == 0 {
		v.add()
		return
	}
	if i < 0 || i >= len(v.scopes) {
		return
	}
	store, err := workspace.LoadStore(dailyWorkspacePath())
	if err != nil {
		v.app.Flash().Err(err)
		return
	}
	NewCommand(v.app).dailyWorkspaceUse(&store, []string{workspaceVerb, "use", v.scopes[i].Name}, func(_, _ string) {
		w := newDailyWorkspace(v.app, store, dailyWorkspaceQueueMode, "")
		if err := v.app.inject(w, false); err != nil {
			v.app.Flash().Err(err)
		}
	})
}

func (v *appBoard) refresh() {
	v.Stop()
	old := v.GetCurrentItem()
	v.Clear()
	v.scopes = nil
	if v.contextName != v.app.Config.ActiveContextName() || v.revision != v.app.Config.DestinationRevision() {
		v.AddItem("Destination changed", "Reopen the dashboard in the active context.", 0, nil)
		return
	}
	store, err := workspace.LoadStore(dailyWorkspacePath())
	if err != nil {
		v.app.Flash().Err(err)
		return
	}
	for i := range store.Scopes {
		scope := &store.Scopes[i]
		if scope.Context == v.contextName {
			v.scopes = append(v.scopes, *scope)
			v.AddItem(tview.Escape(scope.Name)+"   ·   Reading…", tview.Escape(scopeDescription(scope)), 0, nil)
		}
	}
	if len(v.scopes) == 0 {
		v.AddItem("Track your first application   ·   n", "Choose namespaces and a label selector, such as app=checkout.", 0, nil)
		return
	}
	v.SetCurrentItem(max(0, min(old, len(v.scopes)-1)))
	conn := v.app.Conn()
	if conn == nil {
		v.unavailable()
		return
	}
	reader, err := conn.DynDial()
	if err != nil || reader == nil {
		v.unavailable()
		return
	}
	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
	v.cancel = cancel
	generation, scopes := v.generation, v.scopes
	go func() {
		defer cancel()
		for i := range scopes {
			if ctx.Err() == context.Canceled {
				return
			}
			var snap workspace.Snapshot
			if ctx.Err() == nil {
				snap = workspace.Collect(ctx, reader, scopes[i], time.Now())
			}
			main, detail := appSummary(&scopes[i], &snap)
			if !v.app.IsRunning() || ctx.Err() == context.Canceled {
				return
			}
			v.app.QueueUpdateDraw(func() {
				if generation == v.generation && v.current() {
					v.SetItemText(i, tview.Escape(main), tview.Escape(detail))
				}
			})
		}
	}()
}

func (v *appBoard) unavailable() {
	for i := range v.scopes {
		v.SetItemText(i, tview.Escape(v.scopes[i].Name)+"   ·   Unknown", "Connection unavailable. Press r to retry.")
	}
}

func scopeDescription(s *workspace.Scope) string {
	label := s.LabelSelector
	if label == "" {
		label = "all labels"
	}
	return strings.Join(s.Namespaces, ", ") + "   ·   " + label
}

func appSummary(s *workspace.Scope, snap *workspace.Snapshot) (main, detail string) {
	complete := 0
	for _, c := range snap.Coverage {
		if c.State == dailyWorkspaceCoverageComplete && !c.Truncated {
			complete++
		}
	}
	state := "No findings"
	switch {
	case len(snap.Coverage) == 0 || complete == 0:
		state = "Unknown"
	case complete < len(snap.Coverage):
		state = "Partial"
	case len(snap.Resources) == 0:
		state = "Empty"
	case len(snap.Findings) > 0:
		state = "Attention"
	}
	main = fmt.Sprintf("%-22s  %-12s  %d objects   %d findings   %d/%d reads",
		ui.Truncate(s.Name, 22), state, len(snap.Resources), len(snap.Findings), complete, len(snap.Coverage))
	detail = scopeDescription(s)
	if len(snap.Findings) > 0 {
		f := snap.Findings[0]
		detail = f.Kind + "/" + f.Ref.Name + "   " + f.Reason + "   ·   " + detail
	}
	if snap.ObservedAt.IsZero() {
		detail = "Refresh timed out before this scope was read. Press r to retry."
	} else {
		detail = snap.ObservedAt.Format("15:04:05") + "   " + detail
	}
	return main, detail
}
