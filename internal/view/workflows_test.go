// SPDX-License-Identifier: Apache-2.0
// Modified for k9+; see NOTICE.

package view

import (
	"testing"

	"github.com/derailed/tcell/v2"
	"github.com/derailed/tview"
	"github.com/stretchr/testify/require"
)

func TestWorkflowCatalogAndSelectionGuard(t *testing.T) {
	v := capacityViewFixture(t)
	app := v.app
	app.Content.Push(v)
	app.workflowsCmd(nil)
	p := app.Content.GetPrimitive(actionsCommand).(*actionPalette)
	require.True(t, p.workflows)
	require.Len(t, p.entries, len(workflows))
	seen := map[string]bool{}
	for _, entry := range p.entries {
		a := entry.action
		require.False(t, seen[a.ID])
		require.NotEmpty(t, workflowGuide(a.ID))
		require.True(t, a.Handler != nil || a.UnavailableReason != "", a.ID)
		seen[a.ID] = true
	}
	p.query = "capacity"
	p.refresh()
	require.Equal(t, ":capacity", p.entries[0].action.Shortcut)
	p.togglePin()
	p.query = ""
	p.tab = 1
	p.refresh()
	require.Len(t, p.entries, 1)
	p.query = "timeline"
	p.tab = 0
	p.refresh()
	require.Len(t, p.entries, 1)
	require.True(t, p.entries[0].action.Available())
	v.target.UID = "changed-uid"
	p.invoke(0)
	require.Same(t, p, app.Content.GetPrimitive(actionsCommand), "replacement must not open a different investigation")
	require.Same(t, v, app.Content.Top())
	p.close()
}

func TestReviewNavigatorRetainsReportOnResizeAndClick(t *testing.T) {
	v := capacityViewFixture(t)
	require.NotContains(t, drawnText(t, v, 80, 24), "RETAINED RECORDS")
	frame := drawnText(t, v, 128, 32)
	require.Contains(t, frame, "RETAINED RECORDS")
	require.Contains(t, frame, "Limit ranges")
	require.NotContains(t, v.text.GetText(true), "RETAINED RECORDS")
	x, y, w, _ := v.text.GetRect()
	mouse := tcell.NewEventMouse(x+w+3, y+2+6, tcell.ButtonNone, tcell.ModNone)
	used, _ := v.Flex.MouseHandler()(tview.MouseLeftClick, mouse, func(tview.Primitive) {})
	require.True(t, used)
	require.Equal(t, 6, v.activeTab)
	require.Contains(t, drawnText(t, v, 128, 32), "USAGE / REQUESTS")
	action, ok := v.actions.Get(tcell.KeyF4)
	require.True(t, ok)
	action.Action(tcell.NewEventKey(tcell.KeyF4, 0, tcell.ModNone))
	require.NotContains(t, drawnText(t, v, 128, 32), "RETAINED RECORDS")
	require.Contains(t, drawnText(t, v, 80, 24), "No fresh complete sample")
}

func TestHelpJumpsAcrossSections(t *testing.T) {
	_, _, h, _ := helpAcceptanceFixture(t)
	drawnText(t, h, 80, 24)
	h.jumpSection(tcell.NewEventKey(tcell.KeyTab, 0, tcell.ModNone))
	row, _ := h.GetOffset()
	require.Positive(t, row)
	h.jumpSection(tcell.NewEventKey(tcell.KeyBacktab, 0, tcell.ModNone))
	row, _ = h.GetOffset()
	require.Zero(t, row)
}
