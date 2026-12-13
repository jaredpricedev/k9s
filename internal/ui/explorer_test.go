// SPDX-License-Identifier: Apache-2.0
// Modified for k9+; see NOTICE.

package ui_test

import (
	"strings"
	"testing"

	"github.com/derailed/k9s/internal/config"
	"github.com/derailed/k9s/internal/model1"
	"github.com/derailed/k9s/internal/render"
	"github.com/derailed/k9s/internal/ui"
	"github.com/derailed/tcell/v2"
	"github.com/stretchr/testify/require"
)

func newExplorerFixture(t *testing.T) *ui.Table {
	t.Helper()
	table, m := podLayoutFixture(t, false, config.NewStyles())
	table.EnableExplorer()
	header := model1.Header{{Name: "NAME"}, {Name: "STATUS"}, {Name: "READY"}, {Name: "RESTARTS"}, {Name: "VALID", Attrs: model1.Attrs{Wide: true}}, {Name: "LABELS", Attrs: model1.Attrs{Wide: true}}, {Name: "NODE", Attrs: model1.Attrs{Hide: true}}}
	var events []model1.RowEvent
	for _, suffix := range []string{"a1111", "b2222", "c3333", "d4444"} {
		name := "checkout-payment-reconciliation-5ff96bdb65-" + suffix
		check, status, ready := "", "Running", "1/1"
		if suffix == "b2222" || suffix == "d4444" {
			check, status, ready = "check [red] failed\n\x1b[31mtext", render.PhaseCrashLoop, "0/1"
		}
		events = append(events, model1.RowEvent{Row: model1.Row{
			ID: "payments/" + name, Fields: model1.Fields{name, status, ready, "0", check, "private-label", "hidden-node"},
		}})
	}
	m.data = model1.NewTableDataFull(table.GVR(), m.GetNamespace(), header, model1.NewRowEventsWithEvts(events...))
	table.Refresh()
	return table
}

func TestExplorerFollowsRenderedRowsAndFaultFilter(t *testing.T) {
	table := newExplorerFixture(t)
	selected := func(suffix string) {
		t.Helper()
		require.True(t, strings.HasSuffix(table.GetSelectedItem(), suffix), table.GetSelectedItem())
	}
	require.Empty(t, table.FaultAvailability())
	selected("a1111")
	table.ToggleMark()
	table.JumpFault(false)
	selected("b2222")
	table.JumpFault(false)
	selected("d4444")
	table.JumpFault(false)
	selected("b2222")
	table.JumpFault(true)
	selected("d4444")
	require.True(t, table.IsMarked("payments/checkout-payment-reconciliation-5ff96bdb65-a1111"))
	table.SetSortCol("NAME", false)
	table.Refresh()
	selected("d4444")
	table.JumpFault(false)
	selected("b2222")
	table.Filter("a1111|d4444")
	table.JumpFault(true)
	selected("d4444")
	table.Filter("[")
	require.Error(t, table.FilterError())
	table.JumpFault(false)
	selected("d4444")
	table.Filter("a1111")
	require.Contains(t, table.FaultAvailability(), "No faults")
	table.JumpFault(false)
	selected("a1111")
	table.Filter("")
	table.ToggleToast()
	require.Equal(t, 3, table.GetRowCount()) // header and both flags
}

func TestExplorerResizeRetainsIdentityAndHidesExcludedFields(t *testing.T) {
	table := newExplorerFixture(t)
	table.JumpFault(false)
	id := table.GetSelectedItem()
	screen := tcell.NewSimulationScreen("UTF-8")
	require.NoError(t, screen.Init())
	t.Cleanup(screen.Fini)
	draw := func(w, h int) string {
		screen.SetSize(w, h)
		screen.Clear()
		table.SetRect(0, 0, w, h)
		table.Draw(screen)
		require.Equal(t, id, table.GetSelectedItem())
		return layoutScreenText(screen, w, h)
	}
	for _, size := range [][2]int{{132, 33}, {80, 21}, {120, 30}, {80, 21}} {
		frame := draw(size[0], size[1])
		require.Contains(t, frame, "2 flagged")
		require.Contains(t, frame, render.PhaseCrashLoop)
		require.Contains(t, frame, "b2222")
		require.Contains(t, frame, "d4444")
		require.NotContains(t, frame, "hidden-node")
		require.NotContains(t, frame, "private-label")
		if size[0] >= 120 {
			require.Contains(t, frame, "INSPECTOR")
			require.Contains(t, frame, "check [red] failed text")
			require.Contains(t, frame, "Last termination")
		} else {
			require.NotContains(t, frame, "INSPECTOR")
		}
	}
	table.ToggleInspector()
	require.Contains(t, draw(80, 21), "INSPECTOR")
	table.ToggleInspector()
	require.NotContains(t, draw(144, 38), "INSPECTOR")
	table.Filter("nonexistent")
	id = "" // zero matches must not leave an actionable row
	require.Contains(t, draw(144, 38), "Clear filter")
}

func TestExplorerWithoutChecksDoesNotInferHealth(t *testing.T) {
	table, _ := podLayoutFixture(t, false, config.NewStyles())
	table.EnableExplorer()
	table.Refresh()
	id := table.GetSelectedItem()
	require.Contains(t, table.FaultAvailability(), "no fault checks")
	table.JumpFault(false)
	require.Equal(t, id, table.GetSelectedItem())
}

func TestExplorerMarksKeepIdentityAndShowHiddenCount(t *testing.T) {
	table := newExplorerFixture(t)
	uid := "uid-before"
	table.MarkUID = func(_ string) string { return uid }
	table.Select(3, 0)
	id := table.GetSelectedItem()
	table.ToggleMark()
	uid = "uid-after"
	table.Select(1, 0)
	table.SpanMark()
	require.Equal(t, "3 marked", table.MarkSummary())
	original, ok := table.MarkedUID(id)
	require.True(t, ok)
	require.Equal(t, "uid-before", original)
	table.ToggleToast()
	require.Equal(t, "3 marked (2 hidden)", table.MarkSummary())
	screen := tcell.NewSimulationScreen("UTF-8")
	require.NoError(t, screen.Init())
	t.Cleanup(screen.Fini)
	for _, width := range []int{40, 80, 136} {
		screen.SetSize(width, 24)
		table.SetRect(0, 0, width, 24)
		table.Draw(screen)
		frame := layoutScreenText(screen, width, 24)
		require.Contains(t, frame, "3 marked (2 hidden)")
		require.Contains(t, frame, ">*")
	}
	table.ClearMarks()
	_, ok = table.MarkedUID(id)
	require.False(t, ok)
}

func TestExplorerFailureAndSplitPaneGuidance(t *testing.T) {
	table := newExplorerFixture(t)
	table.CmdBuff().SetText("no-results", "", true)
	table.Filter("no-results")
	table.SetLoadFailed(true)
	screen := tcell.NewSimulationScreen("UTF-8")
	require.NoError(t, screen.Init())
	t.Cleanup(screen.Fini)
	screen.SetSize(40, 12)
	table.SetRect(0, 0, 40, 12)
	table.Draw(screen)
	frame := layoutScreenText(screen, 40, 12)
	require.Contains(t, frame, "Resource list unavailable")
	require.Contains(t, frame, "Ctrl-R")
	require.NotEmpty(t, table.InspectorAvailability())
	table.SetLoadFailed(false)
	table.Draw(screen)
	require.Contains(t, layoutScreenText(screen, 40, 12), "No matches")
}
