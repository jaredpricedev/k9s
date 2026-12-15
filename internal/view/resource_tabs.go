// SPDX-License-Identifier: Apache-2.0
// Modified for k9+; see NOTICE.

package view

import (
	"context"
	"fmt"
	"slices"

	"github.com/derailed/k9s/internal"
	"github.com/derailed/k9s/internal/dao"
	"github.com/derailed/k9s/internal/ui"
	"github.com/derailed/k9s/internal/view/cmd"
	"github.com/derailed/tcell/v2"
	"k8s.io/apimachinery/pkg/labels"
)

const maxResourceTabs = 8

// A background tab is only a location. It cannot retain resource objects,
// marks, watches, plugin handlers, dialogs or a pending mutation.
type resourceTab struct {
	resource, namespace, query, selector string
	layout                               ui.ExplorerLayout
	selection                            SelectedResourceTarget
	saved                                bool
}

type resourceTabSet struct {
	context string
	slots   []resourceTab
	active  int
}

func (a *App) tabBrowser() *Browser {
	if !a.Content.IsLast() {
		return nil
	}
	v, ok := a.Content.Top().(ResourceViewer)
	if !ok || v.GetTable() == nil {
		return nil
	}
	b := v.GetTable().browser
	if b == nil || b.instance != "" || b.Path != "" || b.meta == nil || !dao.IsK8sMeta(b.meta) {
		return nil
	}
	return b
}

func (a *App) currentTabs() resourceTabSet {
	set := a.resourceTabs
	name := a.Config.ActiveContextName()
	if len(set.slots) == 0 || set.context != name {
		return resourceTabSet{context: name, slots: make([]resourceTab, 1)}
	}
	return set
}

func (b *Browser) tabLabels() (names []string, active int) {
	if b.app.tabBrowser() != b {
		return nil, -1
	}
	set := b.app.currentTabs()
	names = make([]string, len(set.slots))
	for i := range set.slots {
		if i == set.active {
			names[i] = b.GVR().R()
			if b.CommittedFilter() != "" && len(set.slots) > 1 {
				names[i] += " /" + ui.Truncate(b.CommittedFilter(), 10)
			}
			continue
		}
		t := &set.slots[i]
		names[i] = t.selection.GVR.R()
		if t.namespace != b.app.Config.ActiveNamespace() {
			names[i] += "/" + t.namespace
		}
		if t.query != "" {
			names[i] += " /" + ui.Truncate(t.query, 10)
		}
	}
	return names, set.active
}

func (b *Browser) bindResourceTabs() {
	b.SetResourceTabs(b.tabLabels, func(index int) {
		if b.app.tabBrowser() != b || b.app.Prompt().InCmdMode() || b.CmdBuff().IsActive() {
			return
		}
		switch index {
		case -3:
			set := b.app.currentTabs()
			b.app.switchTab(max(0, set.active-1), true, "")
		case -2:
			b.quickLook()
		case -1:
			b.app.showPicker(nil, paletteNewTab)
		default:
			b.app.switchTab(index, false, "")
		}
	})
	bind := func(key tcell.Key, label string, run func()) {
		action := ui.NewKeyAction(label, func(e *tcell.EventKey) *tcell.EventKey {
			if b.app.tabBrowser() != b || b.app.Prompt().InCmdMode() || b.CmdBuff().IsActive() {
				return e
			}
			run()
			return nil
		}, false)
		action.Category = ui.ActionNavigate
		// The strip owns its navigation hints. Keep the compact menu for row actions.
		action.Opts.Priority = -1
		action.Availability = func() string {
			if b.app.tabBrowser() != b {
				return "Open a top-level Kubernetes resource list first"
			}
			return ""
		}
		b.Actions().Add(key, action)
	}
	bind(ui.KeyPlus, "New resource tab", func() { b.app.showPicker(nil, paletteNewTab) })
	next := func(delta int) {
		set := b.app.currentTabs()
		n := len(set.slots)
		if n == 1 {
			b.app.showPicker(nil, paletteNewTab)
			return
		}
		b.app.switchTab((set.active+n+delta)%n, false, "")
	}
	bind(tcell.KeyTab, "Switch tab", func() { next(1) })
	bind(tcell.KeyBacktab, "Previous resource tab", func() { next(-1) })
	bind(tcell.KeyCtrlX, "Close resource tab", func() {
		set := b.app.currentTabs()
		if len(set.slots) < 2 {
			b.app.Flash().Info("One tab open. Press + to add another.")
			return
		}
		b.app.switchTab(max(0, set.active-1), true, "")
	})
}

func (a *App) openResourceTab(resource string) {
	a.switchTab(0, false, resource)
}

// Commit the tab strip only once the new browser has initialized. A denied
// resource, a stale alias, or a failed namespace switch leaves the owner open.
func (a *App) switchTab(index int, closing bool, resource string) {
	b := a.tabBrowser()
	if b == nil || b.CmdBuff().IsActive() || a.Prompt().InCmdMode() {
		a.Flash().Warn("Return to a resource list to switch tabs")
		return
	}
	set := a.currentTabs()
	set.slots = slices.Clone(set.slots)
	if resource != "" {
		if len(set.slots) >= maxResourceTabs {
			a.Flash().Warn("Eight tabs open. Use Ctrl-X to close one.")
			return
		}
		index = len(set.slots)
		set.slots = append(set.slots, resourceTab{resource: resource, namespace: a.Config.ActiveNamespace()})
	}
	if closing {
		if len(set.slots) < 2 {
			return
		}
		set.slots = slices.Delete(set.slots, set.active, set.active+1)
	} else {
		if index == set.active {
			return
		}
		loc := resourceTab{resource: b.GVR().String(), namespace: a.Config.ActiveNamespace(), query: b.CommittedFilter(),
			layout: b.ExplorerLayout(), selection: b.SelectedResource(), saved: true}
		loc.selection.GVR = b.GVR()
		if sel := b.GetModel().GetLabelSelector(); sel != nil {
			loc.selector = sel.String()
		}
		set.slots[set.active] = loc
	}
	if index < 0 || index >= len(set.slots) {
		return
	}
	prev := a.Config.ActiveNamespace()
	if err := a.restoreTab(&set.slots[index]); err != nil {
		if rollback := a.switchNS(prev); rollback != nil {
			a.Flash().Err(rollback)
			return
		}
		a.Flash().Err(err)
		return
	}
	set.slots[index] = resourceTab{}
	set.active = index
	a.resourceTabs = set
}

func (a *App) restoreTab(t *resourceTab) error {
	p := cmd.NewInterpreter(t.resource)
	gvr, meta, _, err := a.command.viewMetaFor(p)
	if err != nil || gvr.String() != t.resource {
		return fmt.Errorf("resource %s is no longer available", t.resource)
	}
	info, err := dao.MetaAccess.MetaFor(gvr)
	if err != nil || !dao.IsK8sMeta(info) || !slices.Contains(info.Verbs, "list") {
		return fmt.Errorf("cannot list %s", t.resource)
	}
	sel, err := labels.Parse(t.selector)
	if err != nil {
		return err
	}
	if err := a.switchNS(t.namespace); err != nil {
		return err
	}
	if info.Namespaced {
		p.SwitchNS(t.namespace)
	}
	v := a.command.componentFor(gvr, "", meta)
	v.SetCommand(p)
	v.SetLabelSelector(sel, true)
	v.SetFilter(t.query, true)
	if err := v.Init(context.WithValue(a.sessionContext(), internal.KeyApp, a)); err != nil {
		return err
	}
	table := v.GetTable()
	if table.browser == nil {
		v.Stop()
		return fmt.Errorf("cannot open %s in a tab", t.resource)
	}
	if t.saved {
		table.RestoreExplorerLayout(t.layout)
		if t.selection.Err() == nil {
			target := t.selection
			table.browser.sessionSelection = &target
		}
	}
	a.Flash().Clear()
	a.Content.Clear()
	a.Content.Push(v)
	a.Config.SetActiveView(t.resource)
	return nil
}
