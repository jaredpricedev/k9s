// SPDX-License-Identifier: Apache-2.0
// Modified for k9+; see NOTICE.

package ui_test

import (
	"fmt"
	"strings"
	"testing"

	"github.com/derailed/k9s/internal/config"
	"github.com/derailed/k9s/internal/model1"
	"github.com/derailed/k9s/internal/render"
	"github.com/derailed/k9s/internal/ui"
	"github.com/derailed/tcell/v2"
	"github.com/derailed/tview"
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

func TestPodBoardFollowsProjectionAndRecovery(t *testing.T) {
	table, m := podLayoutFixture(t, false, config.NewStyles())
	table.EnableExplorer()
	header := model1.Header{{Name: "NAME"}, {Name: "STATUS"}, {Name: "READY"}, {Name: "RESTARTS"}, {Name: "NODE"},
		{Name: "CPU", Attrs: model1.Attrs{MX: true}}, {Name: "MEM", Attrs: model1.Attrs{MX: true}}, {Name: "VALID", Attrs: model1.Attrs{Wide: true}}}
	setRows := func(recovering bool) {
		t.Helper()
		rows := []model1.Fields{
			{"account", "Running", "1/1", "0", "node-a", "5", "40", ""},
			{"billing", "Running", "1/1", "0", "node-b", "0", "10", ""},
			{"checkout", render.PhaseCrashLoop, "0/1", "2", "node-b", "n/a", "n/a", "failed"},
			{"worker", "Pending", "0/1", "0", render.NAValue, "n/a", "n/a", "unscheduled"},
		}
		if recovering {
			rows[2] = model1.Fields{"checkout", "Running", "1/1", "3", "node-b", "2", "10", ""}
		}
		var events []model1.RowEvent
		for _, fields := range rows {
			events = append(events, model1.RowEvent{Row: model1.Row{ID: "payments/" + fields[0], Fields: fields}})
		}
		m.data = model1.NewTableDataFull(table.GVR(), m.GetNamespace(), header, model1.NewRowEventsWithEvts(events...))
		table.Refresh()
	}
	setRows(false)
	table.ToggleMark()
	require.Contains(t, table.NextNodeAvailability(), "F6")
	table.TogglePodBoard()
	require.Empty(t, table.NextNodeAvailability())
	screen := tcell.NewSimulationScreen("UTF-8")
	require.NoError(t, screen.Init())
	t.Cleanup(screen.Fini)
	draw := func(w, h int) string {
		screen.SetSize(w, h)
		screen.Clear()
		table.SetRect(0, 0, w, h)
		table.Draw(screen)
		return layoutScreenText(screen, w, h)
	}
	table.Select(1, 0)
	table.NextPodNode()
	require.Equal(t, "payments/checkout", table.GetSelectedItem())
	view := draw(144, 36)
	for _, part := range []string{"POD BOARD", "2/4 ready", "2 restarts", "5m CPU", "50Mi memory", "2/4 sampled", "> node-b", "Unassigned", "Watching current results"} {
		require.Contains(t, view, part)
	}
	table.NextPodNode()
	require.Equal(t, "payments/worker", table.GetSelectedItem())
	table.NextPodNode()
	require.Equal(t, "payments/account", table.GetSelectedItem())
	require.True(t, table.IsMarked("payments/account"))
	checkPlacementClicks(t, table, view)
	setRows(true)
	view = draw(144, 36)
	require.Contains(t, view, "3/4 ready")
	require.Contains(t, view, "CrashLoopBackOff -> Running")
	require.Contains(t, view, "7m CPU")
	require.NotContains(t, draw(56, 12), "PLACEMENT")
	require.Equal(t, "payments/checkout", table.GetSelectedItem())
	require.Contains(t, draw(80, 21), "3/4 ready")
	table.CmdBuff().SetText("checkout", "", true)
	table.Filter("checkout")
	view = draw(144, 36)
	require.Contains(t, view, "1/1 ready")
	require.Contains(t, view, "Watching current results")
	require.NotContains(t, view, "Left results")
	require.Contains(t, table.NextNodeAvailability(), "Only one")
	table.TogglePodBoard()
	require.NotContains(t, draw(144, 36), "POD BOARD")
}

func TestPodBoardMissingColumns(t *testing.T) {
	table := newExplorerFixture(t)
	table.TogglePodBoard()
	screen := tcell.NewSimulationScreen("UTF-8")
	require.NoError(t, screen.Init())
	t.Cleanup(screen.Fini)
	screen.SetSize(120, 27)
	table.SetRect(0, 0, 120, 27)
	table.Draw(screen)
	view := layoutScreenText(screen, 120, 27)
	require.Contains(t, view, "n/a CPU")
	require.Contains(t, view, "n/a memory")
	require.NotContains(t, view, "hidden-node")
	require.NotContains(t, view, "Unassigned")
	require.NotEmpty(t, table.NextNodeAvailability())
	table.ToggleToast()
	screen.Clear()
	table.Draw(screen)
	require.Contains(t, layoutScreenText(screen, 120, 27), "0/2 ready")
}

func checkPlacementClicks(t *testing.T, table *ui.Table, view string) {
	t.Helper()
	for y, line := range strings.Split(view, "\n") {
		if !strings.Contains(line, "> node-b") {
			continue
		}
		click := func(x int) {
			event := tcell.NewEventMouse(x, y, tcell.Button1, tcell.ModNone)
			consumed, _ := table.MouseHandler()(tview.MouseLeftClick, event, func(tview.Primitive) {})
			require.True(t, consumed, "click should trigger a redraw without waiting for a watch update")
		}
		click(strings.Index(line, "node-b"))
		require.Equal(t, "payments/checkout", table.GetSelectedItem())
		click(strings.Index(line, "."))
		require.Equal(t, "payments/billing", table.GetSelectedItem())
		click(strings.Index(line, "!"))
	}
	require.Equal(t, "payments/checkout", table.GetSelectedItem())
}

func TestPodBoardDensePlacementKeepsIsolatedFault(t *testing.T) {
	table, m := podLayoutFixture(t, false, config.NewStyles())
	table.EnableExplorer()
	header := model1.Header{{Name: "NAMESPACE"}, {Name: "NAME"}, {Name: "READY"}, {Name: "STATUS"}, {Name: "NODE"}, {Name: "VALID", Attrs: model1.Attrs{Wide: true}}}
	var rows []model1.RowEvent
	for i := range 500 {
		name := fmt.Sprintf("recommendations-75475ff7bd-%05d", i)
		check := ""
		if i == 357 {
			// Both containers can be ready while a separate readiness gate fails.
			check = "readiness gate check failed"
		}
		rows = append(rows, model1.RowEvent{Row: model1.Row{ID: "payments/" + name, Fields: model1.Fields{"payments", name, "2/2", "Running", "node-a", check}}})
	}
	m.data = model1.NewTableDataFull(table.GVR(), m.GetNamespace(), header, model1.NewRowEventsWithEvts(rows...))
	table.Refresh()
	table.TogglePodBoard()
	screen := tcell.NewSimulationScreen("UTF-8")
	require.NoError(t, screen.Init())
	t.Cleanup(screen.Fini)
	screen.SetSize(120, 32)
	table.SetRect(0, 0, 120, 32)
	table.Draw(screen)
	view := layoutScreenText(screen, 120, 32)
	require.Contains(t, view, "499/500 ready")
	for y, line := range strings.Split(view, "\n") {
		if !strings.Contains(line, "> node-a") {
			continue
		}
		x := strings.Index(line, "!")
		require.Positive(t, x)
		table.MouseHandler()(tview.MouseLeftClick, tcell.NewEventMouse(x, y, tcell.Button1, tcell.ModNone), func(tview.Primitive) {})
	}
	require.Equal(t, "payments/recommendations-75475ff7bd-00357", table.GetSelectedItem())
	table.Draw(screen)
	view = layoutScreenText(screen, 120, 32)
	require.Contains(t, view, "recommendations-75475ff7bd-00357")
	require.Contains(t, view, "Check readiness probes and gates")
}
