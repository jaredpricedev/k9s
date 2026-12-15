// SPDX-License-Identifier: Apache-2.0
// Modified for k9+; see NOTICE.

package view

import (
	"fmt"

	"github.com/derailed/k9s/internal/client"
	"github.com/derailed/k9s/internal/model"
	"github.com/derailed/k9s/internal/ui"
	"github.com/derailed/tcell/v2"
	"github.com/derailed/tview"
	"k8s.io/apimachinery/pkg/apis/meta/v1/unstructured"
)

const quickLookPage = "resource-quick-look"

type quickLook struct {
	*tview.Box
	browser  *Browser
	revision uint64
	target   SelectedResourceTarget
}

func (b *Browser) bindQuickLook() {
	action := ui.NewKeyAction("Quick look", func(*tcell.EventKey) *tcell.EventKey { b.quickLook(); return nil }, false)
	action.Category = ui.ActionInspect
	b.Actions().Add(ui.KeyDot, action)
}

// Keep the list and its watch alive. There is no second request and the
// preview cannot invoke actions on a moving target.
func (b *Browser) quickLook() {
	a := b.app
	if a.Prompt().InCmdMode() || a.Content.IsTopDialog() || b.CmdBuff().IsActive() {
		return
	}
	q := &quickLook{Box: tview.NewBox(), browser: b, revision: a.Config.DestinationRevision()}
	q.SetInputCapture(q.key)
	a.Content.AddPage(quickLookPage, q, true, true)
	a.Menu().ShowModalHints(model.MenuHints{
		{Mnemonic: "j/k", Description: "Move", Priority: 1, Visible: true},
		{Mnemonic: "esc", Description: "Back", Priority: 2, Visible: true},
	})
	a.SetFocus(q)
}

func (*quickLook) IsDialog() bool { return true }
func (q *quickLook) Draw(screen tcell.Screen) {
	x, y, w, h := q.GetRect()
	if q.revision != q.browser.app.Config.DestinationRevision() {
		return
	}
	b := q.browser
	var facts []string
	q.target = SelectedResourceTarget{}
	if b.GVR().String() == client.PodGVR.String() && b.app.factory != nil && w >= 44 && h >= 12 && b.GetSelectedItem() != "" {
		q.target = b.SelectedResource()
		if q.target.Err() == nil && q.target.UID != "" {
			if obj, err := b.app.factory.CachedGet(q.target.GVR, b.GetNamespace(), q.target.Path()); err == nil {
				if pod, ok := obj.(*unstructured.Unstructured); ok && pod.GetUID() == q.target.UID {
					facts = containerFacts(pod)
				}
			}
		}
	}
	b.DrawQuickLook(screen, x, y, w, h, facts, q.target.UID != "" && q.target.Err() == nil)
}
func (q *quickLook) close() {
	a := q.browser.app
	a.Content.RemovePage(quickLookPage)
	if top := a.Content.Top(); top != nil {
		a.Menu().StackTop(top)
		a.SetFocus(top)
	}
}
func (q *quickLook) key(e *tcell.EventKey) *tcell.EventKey {
	b := q.browser
	if q.revision != b.app.Config.DestinationRevision() {
		q.close()
		return nil
	}
	switch ui.AsKey(e) {
	case tcell.KeyEnter:
		if q.target.Err() != nil || q.target.UID == "" {
			return nil
		}
		target := b.SelectedResource()
		if target.Err() != nil || target.UID != q.target.UID || target.Path() != q.target.Path() || target.Context != q.target.Context {
			q.close()
			b.app.Flash().Warn("Pod changed. Check the selection and reopen Quick look.")
			return nil
		}
		q.close()
		b.app.openTargetInspection(target, troubleshootCommand)
	case tcell.KeyEscape, ui.KeyDot, ui.KeyQ, tcell.KeyCtrlC:
		q.close()
	case tcell.KeyF3, tcell.KeyF5:
		b.JumpFault(e.Key() == tcell.KeyF5)
	case tcell.KeyUp, ui.KeyK:
		q.move(-1)
	case tcell.KeyDown, ui.KeyJ:
		q.move(1)
	}
	return nil
}
func (q *quickLook) move(delta int) {
	b := q.browser
	if n := b.GetRowCount() - 1; n > 0 {
		b.Select(min(n, max(1, b.GetSelectedRowIndex()+delta)), 0)
	}
}
func (q *quickLook) MouseHandler() func(tview.MouseAction, *tcell.EventMouse, func(tview.Primitive)) (bool, tview.Primitive) {
	return func(action tview.MouseAction, _ *tcell.EventMouse, _ func(tview.Primitive)) (bool, tview.Primitive) {
		switch action {
		case tview.MouseScrollUp:
			q.move(-1)
		case tview.MouseScrollDown:
			q.move(1)
		case tview.MouseLeftClick:
			q.close()
		}
		return true, nil
	}
}

// Never show arguments, environment, annotations, termination messages or
// arbitrary object data. Do not copy the status subtree while scrubbing.
func containerFacts(pod *unstructured.Unstructured) []string {
	var facts []string
	for _, field := range []string{"initContainerStatuses", "containerStatuses"} {
		raw, _, _ := unstructured.NestedFieldNoCopy(pod.Object, "status", field)
		statuses, _ := raw.([]any)
		for _, item := range statuses {
			status, ok := item.(map[string]any)
			if !ok {
				continue
			}
			name, _, _ := unstructured.NestedString(status, "name")
			if name == "" {
				continue
			}
			for _, phase := range []string{"state", "lastState"} {
				code, ok, _ := unstructured.NestedInt64(status, phase, "terminated", "exitCode")
				if !ok {
					continue
				}
				reason, _, _ := unstructured.NestedString(status, phase, "terminated", "reason")
				facts = append(facts, fmt.Sprintf("%s   Last exit %d   %s", name, code, reason))
				if len(facts) == 2 {
					return facts
				}
				break
			}
		}
	}
	return facts
}
