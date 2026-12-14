// SPDX-License-Identifier: Apache-2.0
// Modified for k9+; see NOTICE.
package ui

import (
	"github.com/derailed/tcell/v2"
	"github.com/derailed/tview"
)

// SetGlance attaches an optional bottom panel to this browser. A nil
// provider restores the user's previous inspector and width preferences.
func (t *Table) SetGlance(provider func() (string, []string)) {
	t.explorer.glance = provider
}

// Use the separator already reserved beneath the title. Keep the lower
// shortcut line dedicated to the current resource and its available actions.
func (t *Table) drawDiscovery(sc tcell.Screen, x, y, w, h int) {
	if h < 10 || w < 32 {
		return
	}
	p := t.styles.Semantic()
	keys := "F8 Workflows   F9 Glance   F10 Packs   F11 Apps   Ctrl-O Actions"
	if w < 68 {
		keys = "F8 Guide  F9 Glance  F10 Packs  F11 Apps"
	}
	if w < 44 {
		keys = "F9 Glance  F10 Packs  F11 Apps"
	}
	if t.explorer.glance != nil {
		keys = "F9 Close   F10 Packs   F11 Apps   F8 Workflows"
	}
	tview.Print(sc, keys, x+2, y+1, w-4, tview.AlignLeft, p.Focus.Color())
}

func (t *Table) drawGlance(sc tcell.Screen, x, y, w, h int) {
	title, lines := t.explorer.glance()
	colors := t.styles.Semantic()
	bg := colors.Panel.Color()
	normal := tcell.StyleDefault.Background(bg)
	for dy := range h {
		for dx := range w {
			sc.SetContent(x+dx, y+dy, ' ', nil, normal)
		}
	}
	label := "F9 Close"
	tview.Print(sc, "[::b]"+tview.Escape(Truncate(explorerText(title), w-16)), x+2, y, w-16, tview.AlignLeft, colors.Focus.Color())
	tview.Print(sc, label, x+2, y, w-4, tview.AlignRight, colors.Muted.Color())
	row := 1
	for _, line := range lines {
		if row >= h {
			break
		}
		for _, part := range tview.WordWrap(tview.Escape(Truncate(explorerText(line), 2*(w-4))), w-4) {
			if row >= h {
				return
			}
			tview.Print(sc, part, x+2, y+row, w-4, tview.AlignLeft, colors.Text.Color())
			row++
		}
	}
}
