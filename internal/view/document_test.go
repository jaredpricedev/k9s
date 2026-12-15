// SPDX-License-Identifier: Apache-2.0
// Modified for k9+; see NOTICE.

package view

import (
	"strings"
	"testing"

	"github.com/derailed/k9s/internal/config/mock"
	"github.com/derailed/k9s/internal/ui"
	"github.com/derailed/tcell/v2"
	"github.com/derailed/tview"
	"github.com/stretchr/testify/require"
)

const documentOutlineLabel = "OUTLINE"

func TestDocumentYAMLSectionJumpsAndResizingPreserveCopyBuffer(t *testing.T) {
	app := NewApp(mock.NewMockConfig(t))
	app.Config.K9s.UI.NoIcons = true
	body := "apiVersion: v1\nkind: Pod\nmetadata:\n  name: [example]\n  description: " + strings.Repeat("test", 150) +
		"\nspec:\n" + strings.Repeat("  - name: container\n", 30) + "status:\n  phase: Pending"
	d := NewDetails(app, yamlAction, "apps/one", contentYAML, true).Update(body)
	require.NoError(t, d.Init(t.Context()))
	defer d.Stop()
	d.setFullScreen(false)
	frame := drawnText(t, d, 80, 20)
	require.Contains(t, frame, "F3/F5 Sections")
	require.NotContains(t, frame, documentOutlineLabel)
	require.Len(t, d.document.sections, 4)
	d.keyboard(tcell.NewEventKey(tcell.KeyF3, 0, tcell.ModNone))
	d.keyboard(tcell.NewEventKey(tcell.KeyF3, 0, tcell.ModNone))
	for _, width := range []int{80, 136, 80} {
		frame = drawnText(t, d, width, 20)
		require.Contains(t, frame, "> spec:")
		require.Contains(t, frame, "L6-")
		require.Equal(t, body, sanitizeEsc(d.text.GetText(true)))
	}
	d.keyboard(tcell.NewEventKey(tcell.KeyF4, 0, tcell.ModNone))
	frame = drawnText(t, d, 80, 20)
	require.Contains(t, frame, documentOutlineLabel)
	require.Contains(t, frame, "> spec:")
	d.keyboard(tcell.NewEventKey(tcell.KeyF5, 0, tcell.ModNone))
	require.Contains(t, drawnText(t, d, 80, 20), "> metadata:")
	d.toggleFullScreenCmd(nil)
	require.NotContains(t, drawnText(t, d, 80, 20), documentOutlineLabel)
	require.Equal(t, body, sanitizeEsc(d.text.GetText(true)))
}

func TestDocumentInspectionWordWrapAndSearch(t *testing.T) {
	app := NewApp(mock.NewMockConfig(t))
	body := "CURRENT FINDINGS\n" + strings.Repeat("Evidence includes a very long message. ", 15) +
		"\nNEXT CHECKS\n" + strings.Repeat("Check Pod status\n", 25) + "LIMITATIONS\nno metrics"
	d := NewDetails(app, "Snapshot", "apps/api", contentInspection, true).Update(body)
	require.NoError(t, d.Init(t.Context()))
	defer d.Stop()
	d.setFullScreen(false)
	frame := drawnText(t, d, 120, 21)
	require.Contains(t, frame, documentOutlineLabel)
	d.keyboard(tcell.NewEventKey(tcell.KeyF3, 0, tcell.ModNone))
	frame = drawnText(t, d, 120, 21)
	require.Contains(t, strings.Split(frame, "\n")[1], "> NEXT CHECKS")
	d.cmdBuff.SetText("status", "", true)
	d.nextCmd(nil)
	require.Contains(t, drawnText(t, d, 80, 21), "Match 2/25")
	d.StylesChanged(app.Styles)
	require.Contains(t, drawnText(t, d, 80, 21), "Match 2/25")
	d.cmdBuff.SetText("missing", "", true)
	d.prevCmd(nil)
	require.Zero(t, d.currentRegion)
	require.Contains(t, drawnText(t, d, 80, 21), "No matches")
	require.Equal(t, body, d.text.GetText(true))
	d.Update("CURRENT FINDINGS\nmissing status\nLIMITATIONS")
	require.Contains(t, drawnText(t, d, 80, 21), "Match 1/1")
}

func TestDocumentLiveDescribeAndShortDocumentJumpWrap(t *testing.T) {
	v := NewLiveView(NewApp(mock.NewMockConfig(t)), "Fixture", nil)
	require.NoError(t, v.Init(t.Context()))
	defer v.Stop()
	v.title = "Describe"
	v.setFullScreen(false)
	v.autoRefresh = true
	body := "Name: api\nContainers:\n  main:\n    Image: image:v1\nConditions:\n  Ready: False\nEvents:\n  Scheduled"
	v.text.SetText(colorizeYAML(v.app.Styles.Views().Yaml, body))
	frame := drawnText(t, v, 120, 22)
	require.Contains(t, frame, "Auto-refresh")
	require.Contains(t, frame, documentOutlineLabel)
	require.Len(t, v.document.sections, 4)
	v.keyboard(tcell.NewEventKey(tcell.KeyF5, 0, tcell.ModNone))
	require.Contains(t, drawnText(t, v, 120, 22), "> Events:")
	v.keyboard(tcell.NewEventKey(tcell.KeyF3, 0, tcell.ModNone))
	require.Contains(t, drawnText(t, v, 120, 22), "> Name: api")
	require.Equal(t, body, v.text.GetText(true))
}

func TestDocumentRespectsEmbeddedLayoutAndShortcuts(t *testing.T) {
	d := NewDetails(NewApp(mock.NewMockConfig(t)), "Report", "offline", contentInspection, true)
	require.NoError(t, d.Init(t.Context()))
	defer d.Stop()
	d.Flex.Clear().SetDirection(tview.FlexRow).AddItem(tview.NewTextView().SetText("Report tabs"), 1, 0, false).AddItem(d.text, 0, 1, true)
	d.actions.Add(tcell.KeyF3, ui.NewKeyAction("Custom", nil, true))
	d.Update("CURRENT FINDINGS\nNEXT CHECKS")
	frame := drawnText(t, d, 120, 22)
	require.Contains(t, frame, "Report tabs")
	require.NotContains(t, frame, documentOutlineLabel)
	action, ok := d.actions.Get(tcell.KeyF3)
	require.True(t, ok)
	require.Equal(t, "Custom", action.Description)
}

func TestDocumentRegionConversionPreservesLiteralDelimiters(t *testing.T) {
	const line = `args: "<<< >>>" <<<"search_0">>>arg1<<<"">>> <<< >>> <<<"search_1">>>arg2<<<"">>>`
	require.Equal(t, `args: "<<< >>>" ["search_0"]arg1[""] <<< >>> ["search_1"]arg2[""]`, enableRegion(line))
}
