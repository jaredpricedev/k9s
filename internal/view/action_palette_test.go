// SPDX-License-Identifier: Apache-2.0
// Modified for k9+; see NOTICE.

package view

import (
	"testing"

	"github.com/derailed/k9s/internal/config/mock"
	"github.com/derailed/k9s/internal/ui"
	"github.com/derailed/tcell/v2"
	"github.com/stretchr/testify/require"
)

func TestPaletteGroupsPinsAndLiveAvailability(t *testing.T) {
	app := NewApp(mock.NewMockConfig(t))
	owner := &discoveryOwner{Details: NewDetails(app, "stream", "", contentTXT, false)}
	calls := 0
	disabled := ""
	action := ui.NewKeyAction("Inspect sample", func(*tcell.EventKey) *tcell.EventKey { calls++; return nil }, true)
	action.Availability = func() string { return disabled }
	owner.actions.Add(ui.KeyL, action)
	app.Content.Push(owner)
	app.actionsCmd(nil)
	p := app.Content.GetPrimitive(actionsCommand).(*actionPalette)
	key := func(k tcell.Key) { p.keyboard(tcell.NewEventKey(k, 0, tcell.ModNone)) }
	search := func(s string) {
		for _, r := range s {
			p.keyboard(tcell.NewEventKey(tcell.KeyRune, r, tcell.ModNone))
		}
	}
	search("sample insp")
	require.Len(t, p.entries, 1)
	key(tcell.KeyCtrlP)
	key(tcell.KeyCtrlU)
	key(tcell.KeyTab)
	require.Len(t, p.entries, 1)
	require.Equal(t, action.ID, p.entries[0].action.ID)
	key(tcell.KeyTab)
	for _, entry := range p.entries {
		require.Equal(t, ui.ActionInspect, entry.action.Category)
	}
	key(tcell.KeyBacktab)
	disabled = "Collector stopped"
	key(tcell.KeyEnter)
	require.Zero(t, calls, "availability is rechecked even when the displayed snapshot is older")
	require.Same(t, p, app.Content.GetPrimitive(actionsCommand))
	key(tcell.KeyEscape)
	app.actionsCmd(nil)
	p = app.Content.GetPrimitive(actionsCommand).(*actionPalette)
	key(tcell.KeyTab)
	require.Len(t, p.entries, 1)
	disabled = ""
	key(tcell.KeyEnter)
	require.Zero(t, calls, "an action shown as disabled must never dispatch until reopened")
	key(tcell.KeyCtrlA)
	require.Empty(t, p.entries)
	key(tcell.KeyEnter)
	require.Zero(t, calls)
	key(tcell.KeyCtrlA)
	key(tcell.KeyCtrlP)
	require.Empty(t, p.entries)
	key(tcell.KeyEscape)
	require.Empty(t, app.actionPins)
	require.Zero(t, owner.stops)
}

func TestPaletteKeepsQueryLiteralAndExplainsDisabledSelection(t *testing.T) {
	app := NewApp(mock.NewMockConfig(t))
	app.Config.K9s.ReadOnly = true
	owner := &discoveryOwner{Details: NewDetails(app, "stream", "", contentTXT, false)}
	owner.actions.Add(ui.KeyD, ui.NewKeyActionWithOpts("[red] delete", func(*tcell.EventKey) *tcell.EventKey { t.Fatal("read-only action ran"); return nil }, ui.ActionOpts{Dangerous: true}))
	app.Content.Push(owner)
	app.actionsCmd(nil)
	p := app.Content.GetPrimitive(actionsCommand).(*actionPalette)
	p.query = "[red]"
	p.refresh()
	require.Len(t, p.entries, 1)
	screen := tcell.NewSimulationScreen("UTF-8")
	require.NoError(t, screen.Init())
	t.Cleanup(screen.Fini)
	for _, width := range []int{80, 150, 80} {
		screen.SetSize(width, 24)
		p.SetRect(0, 0, width, 24)
		p.Draw(screen)
		text := investigationAcceptanceFrame(screen)
		for _, label := range []string{"1 result", "/ [red]", "[red] delete", "Read-only mode", "Ctrl-P Pin"} {
			require.Contains(t, text, label)
		}
	}
	p.close()
}

func TestResourcePickerExactTermsOutrankPinnedPartialMatch(t *testing.T) {
	app := NewApp(mock.NewMockConfig(t))
	pod := ui.ActionDescriptor{ID: "jump.v1/pods", Label: "Pod  (po)", Shortcut: ":v1/pods", Category: "Workload", Discoverable: true, SearchTerms: []string{"Pod", "po", "pods", "v1/pods"}}
	metrics := ui.ActionDescriptor{ID: "jump.metrics.k8s.io/v1beta1/pods", Label: "PodMetrics", Shortcut: ":metrics.k8s.io/v1beta1/pods", Category: "Cluster", Discoverable: true, SearchTerms: []string{"PodMetrics", "pods"}}
	app.actionPins = map[actionPin]bool{{metrics.ID, metrics.Shortcut}: true}
	p := &actionPalette{Picker: NewPicker(), app: app, resources: true, tabs: resourceTabs, catalog: []ui.ActionDescriptor{pod, metrics}}
	p.refresh()
	require.Equal(t, metrics.ID, p.entries[0].action.ID)
	for _, q := range []string{"PoD", "PO", "pods", "v1/pods", ":v1/pods"} {
		p.query = q
		p.refresh()
		require.NotEmpty(t, p.entries)
		require.Equal(t, pod.ID, p.entries[0].action.ID, q)
	}
}
