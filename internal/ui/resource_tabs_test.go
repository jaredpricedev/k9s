// SPDX-License-Identifier: Apache-2.0
// Modified for k9+; see NOTICE.

package ui_test

import (
	"strings"
	"testing"

	"github.com/derailed/tcell/v2"
	"github.com/derailed/tview"
	"github.com/stretchr/testify/require"
)

func TestResourceTabStripReflowsAndRetainsTheActiveTab(t *testing.T) {
	table := newExplorerFixture(t)
	names := []string{"pods", "services", "jobs", "statefulsets", "deployments", "nodes", "ingresses", "endpoints"}
	active := len(names) - 1
	clicked := 0
	table.SetResourceTabs(func() ([]string, int) { return names, active }, func(tab int) { clicked = tab })
	screen := tcell.NewSimulationScreen("UTF-8")
	require.NoError(t, screen.Init())
	t.Cleanup(screen.Fini)
	for _, w := range []int{136, 80, 42, 80, 136} {
		screen.SetSize(w, 26)
		screen.Clear()
		table.SetRect(0, 0, w, 26)
		table.Draw(screen)
		line := strings.SplitN(layoutScreenText(screen, w, 26), "\n", 2)[0]
		require.Contains(t, line, "> en")
		require.Contains(t, line, ". Quick look")
		click := func(label string, want int) {
			clicked = 99
			at := strings.Index(line, label)
			require.GreaterOrEqual(t, at, 0)
			x := len([]rune(line[:at]))
			consumed, _ := table.MouseHandler()(tview.MouseLeftClick, tcell.NewEventMouse(x, 0, tcell.Button1, tcell.ModNone), func(tview.Primitive) {})
			require.True(t, consumed)
			require.Equal(t, want, clicked)
		}
		click("> en", active)
		click("+ ", -1)
		click(". Quick", -2)
		if w >= 80 {
			click("Tab Next", 0)
			click("^X Close", -3)
		}
	}
}

func TestQuickLookAndSmallDockLeadWithTheFailure(t *testing.T) {
	table := newExplorerFixture(t)
	table.JumpFault(false)
	table.ToggleMark()
	id := table.GetSelectedItem()
	screen := tcell.NewSimulationScreen("UTF-8")
	require.NoError(t, screen.Init())
	t.Cleanup(screen.Fini)
	screen.SetSize(80, 21)
	table.SetRect(0, 0, 80, 21)
	table.ToggleInspector()
	table.Draw(screen)
	frame := layoutScreenText(screen, 80, 21)
	require.Contains(t, frame, "check [red] failed text")
	require.Contains(t, frame, "Last termination")
	table.DrawQuickLook(screen, 0, 0, 80, 21, []string{"api   Last exit 137   OOMKilled"}, true)
	frame = layoutScreenText(screen, 80, 21)
	for _, text := range []string{"QUICK LOOK", "check [red] failed text", "Last exit 137", "Enter Investigate"} {
		require.Contains(t, frame, text)
	}
	require.NotContains(t, frame, "hidden-node")
	require.NotContains(t, frame, "private-label")
	require.Equal(t, id, table.GetSelectedItem())
	require.True(t, table.IsMarked(id))
}
