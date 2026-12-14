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

const windowNameColumn = "NAME"
const windowStatusColumn = "STATUS"
const windowCheckColumn = "VALID"

func windowFixture(t *testing.T) (*ui.Table, *podLayoutModel, tcell.SimulationScreen, *int) {
	t.Helper()
	table, m := podLayoutFixture(t, false, config.NewStyles())
	table.EnableExplorer()
	formatted := 0
	header := model1.Header{{Name: windowNameColumn}, {Name: windowStatusColumn, Attrs: model1.Attrs{Decorator: func(s string) string { formatted++; return s }}}, {Name: windowCheckColumn, Attrs: model1.Attrs{Wide: true}}}
	rows := model1.NewRowEvents(500)
	for i := 1; i <= 500; i++ {
		name := fmt.Sprintf("worker-%03d", i)
		fault := ""
		if i == 397 {
			fault = "not ready"
		}
		rows.Add(model1.RowEvent{Row: model1.Row{ID: "payments/" + name, Fields: model1.Fields{name, render.PhaseRunning, fault}}})
	}
	m.data = model1.NewTableDataFull(table.GVR(), m.GetNamespace(), header, rows)
	screen := tcell.NewSimulationScreen("UTF-8")
	require.NoError(t, screen.Init())
	t.Cleanup(screen.Fini)
	resize := func(w, h int) {
		screen.SetSize(w, h)
		table.SetRect(0, 0, w, h)
		table.Draw(screen)
	}
	resize(120, 28)
	formatted = 0
	return table, m, screen, &formatted
}

func TestExplorerWindow(t *testing.T) {
	table, _, screen, calls := windowFixture(t)
	table.Refresh()
	table.Draw(screen)
	require.Equal(t, 501, table.GetRowCount())
	require.Positive(t, *calls)
	require.Less(t, *calls, 40)
	before := *calls
	table.Draw(screen)
	require.Equal(t, before, *calls)
	table.JumpFault(false)
	require.Equal(t, "payments/worker-397", table.GetSelectedItem())
	require.Equal(t, "worker-397", strings.TrimSpace(table.GetCell(397, 0).Text))
	table.ToggleMark()
	table.Draw(screen)
	require.Contains(t, layoutScreenText(screen, 120, 28), "worker-397")
	require.Less(t, *calls-before, 40)

	key := func(k tcell.Key) {
		table.InputHandler()(tcell.NewEventKey(k, 0, tcell.ModNone), func(tview.Primitive) {})
		table.Draw(screen)
	}
	key(tcell.KeyEnd)
	require.Equal(t, "payments/worker-500", table.GetSelectedItem())
	key(tcell.KeyPgUp)
	prev := table.GetSelectedRowIndex()
	require.Less(t, prev, 500)
	key(tcell.KeyPgDn)
	require.Equal(t, 500, table.GetSelectedRowIndex())
	key(tcell.KeyHome)
	require.Equal(t, 1, table.GetSelectedRowIndex())
	before = *calls
	table.SpanMark()
	require.Less(t, *calls-before, 3, "reading range IDs must not format the intervening rows")
	marked, hidden := table.MarkCounts()
	require.Equal(t, 397, marked)
	require.Zero(t, hidden)
}
func TestExplorerWindowRefresh(t *testing.T) {
	table, m, screen, _ := windowFixture(t)
	table.Refresh()
	table.Select(397, 0)
	table.ShowDeleted()
	table.Select(1, 0)
	table.Draw(screen)
	table.Select(397, 0)
	table.Draw(screen)
	require.NotZero(t, table.GetCell(397, 0).Attributes&tcell.AttrDim)
	re, ok := m.data.FindRow("payments/worker-397")
	require.True(t, ok)
	re.Row.Fields[1] = render.PhaseCrashLoop
	table.SetSortCol(windowNameColumn, false)
	table.Refresh()
	require.Equal(t, 104, table.GetSelectedRowIndex())
	require.Equal(t, "payments/worker-397", table.GetSelectedItem())
	require.Contains(t, table.GetCell(104, 1).Text, render.PhaseCrashLoop)
	require.Zero(t, table.GetCell(104, 0).Attributes&tcell.AttrDim)
	screen.SetSize(80, 19)
	table.SetRect(0, 0, 80, 19)
	table.Draw(screen)
	require.Contains(t, layoutScreenText(screen, 80, 19), render.PhaseCrashLoop)
	require.Equal(t, 500, table.GetFilteredData().RowCount())
	table.Filter("worker-397")
	require.Equal(t, 2, table.GetRowCount())
	require.Equal(t, "payments/worker-397", table.GetSelectedItem())
	table.Filter("no-such-row")
	require.Equal(t, 1, table.GetRowCount())
	table.Filter("")
	table.Draw(screen)
	require.Equal(t, 501, table.GetRowCount())
	require.Equal(t, "payments/worker-500", table.GetSelectedItem())
}

func TestExplorerWindowOrdering(t *testing.T) {
	table, m, screen, _ := windowFixture(t)
	table.Refresh()
	table.Select(200, 0)
	table.Refresh()
	require.Equal(t, "payments/worker-200", table.GetSelectedItem())
	// Change only an offscreen sort field on the same backing slice.
	re, ok := m.data.RowAt(499)
	require.True(t, ok)
	re.Row.Fields[0] = "aaa"
	table.Refresh()
	require.Equal(t, 201, table.GetSelectedRowIndex())
	require.Equal(t, "payments/worker-200", table.GetSelectedItem())
	require.Equal(t, "aaa", strings.TrimSpace(table.GetCell(1, 0).Text))
	// A new unsorted snapshot must also be sorted, even at unchanged size.
	rows := model1.NewRowEvents(500)
	for i := 499; i >= 0; i-- {
		event, found := m.data.RowAt(i)
		require.True(t, found)
		rows.Add(event)
	}
	m.data = model1.NewTableDataFull(table.GVR(), m.GetNamespace(), m.data.Header(), rows)
	table.Refresh()
	require.Equal(t, 201, table.GetSelectedRowIndex())
	require.Equal(t, "payments/worker-200", table.GetSelectedItem())
	table.Draw(screen)
	require.Contains(t, layoutScreenText(screen, 120, 28), "worker-200")
}
