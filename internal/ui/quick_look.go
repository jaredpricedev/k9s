// SPDX-License-Identifier: Apache-2.0
// Modified for k9+; see NOTICE.

package ui

import (
	"fmt"
	"strings"

	"github.com/derailed/k9s/internal/config"
	"github.com/derailed/k9s/internal/render"
	"github.com/derailed/tcell/v2"
	"github.com/derailed/tview"
)

// Dim keeps the list and cursor legible behind a transient picker or preview.
func Dim(sc tcell.Screen, x, y, w, h int, p *config.SemanticPalette) {
	for row := y; row < y+h; row++ {
		for col := x; col < x+w; {
			r, c, s, size := sc.GetContent(col, row)
			fg, bg, _ := s.Decompose()
			// The two halves of a gauge cell are independent pixels.
			if r == '▀' {
				ink := func(pixel tcell.Color) tcell.Color {
					if pixel == p.Panel.Color() {
						return p.Canvas.Color()
					}
					return p.Selected.Color()
				}
				sc.SetContent(col, row, r, nil, tcell.StyleDefault.Foreground(ink(fg)).Background(ink(bg)))
				col++
				continue
			}
			if bg != p.Selected.Color() {
				bg = p.Canvas.Color()
			} else {
				bg = p.Panel.Color()
			}
			sc.SetContent(col, row, r, c, tcell.StyleDefault.Foreground(p.Selected.Color()).Background(bg).Dim(true))
			col += max(1, size)
		}
	}
}

func (t *Table) DrawQuickLook(sc tcell.Screen, x, y, w, h int, facts []string, inspect bool) {
	p := t.styles.Semantic()
	Dim(sc, x, y, w, h, &p)
	if w < 44 || h < 12 {
		paintLabel(sc, x, y, w, Truncate("Quick look needs 44 x 12. Esc closes.", w), p.Warning, p.Panel)
		return
	}
	height := 17 + len(facts)
	if !t.isPodTable() {
		height = 14
	}
	width, height := min(w-2, 80), min(h-1, height)
	x, y = x+(w-width)/2, y+(h-height)/2
	for row := range height {
		paintLabel(sc, x, y+row, width, "", p.Text, p.Panel)
	}
	write := func(row, offset, size int, color config.Color, bold bool, text string) {
		if row < 0 || row >= height || size < 1 {
			return
		}
		label := tview.Escape(Truncate(text, size))
		if bold {
			label = "[::b]" + label
		}
		tview.Print(sc, label, x+offset, y+row, size, tview.AlignLeft, config.ReadableForeground(color.Color(), p.Panel.Color()))
	}
	selected := t.GetSelectedRowIndex()
	paintLabel(sc, x, y, width, "", p.Text, p.Selected)
	paintLabel(sc, x, y, 16, "QUICK LOOK", p.Canvas, p.Focus)
	write(0, 18, width-34, p.Category, true, t.gvr.R())
	write(0, width-13, 13, p.Text, true, fmt.Sprintf("%d / %d", min(selected, max(0, t.GetRowCount()-1)), max(0, t.GetRowCount()-1)))
	keys := t.previewKeys(width, inspect)
	paintLabel(sc, x, y+height-1, width, keys, p.Focus, p.Selected)
	id, ok := t.GetRowID(selected)
	if !ok || id == "" || t.renderedFilter == nil || t.explorer.loadFailed {
		write(3, 3, width-6, p.Muted, false, "No current row to preview")
		return
	}
	event, ok := t.renderedFilter.FindRow(id)
	if !ok {
		return
	}
	value := t.inspectorFields(t.renderedFilter.Header(), event.Row.Fields)
	name := inspectorIdentity(id, value)
	write(2, 3, width-6, p.Text, true, fitResourceName(name, width-6))
	check := value("VALID")
	state, color := t.previewState(value, &p)
	write(3, 3, width-6, color, true, state)
	line := 5
	if check != "" {
		paintLabel(sc, x+2, y+line, 11, "FLAGGED", p.Canvas, p.Warning)
		for i, part := range tview.WordWrap(tview.Escape(check), width-17) {
			if i >= 2 || line >= height-4 {
				break
			}
			tview.Print(sc, part, x+14, y+line, width-17, tview.AlignLeft, config.ReadableForeground(p.Text.Color(), p.Panel.Color()))
			line++
		}
		line++
	}
	for _, fact := range facts {
		if line >= height-4 {
			break
		}
		write(line, 3, width-6, p.Text, false, explorerText(fact))
		line++
	}
	if inspect {
		write(line, 3, width-6, p.Focus, true, "Enter   Investigate conditions, exits and events")
	} else {
		write(line, 3, width-6, p.Focus, true, "After Esc   "+t.investigationTip(state, check != ""))
	}
	line += 2
	if line >= height-2 {
		return
	}
	t.previewFields(write, func(field string) string {
		if field == explorerStatus || field == "STATE" {
			return ""
		}
		return value(field)
	}, &p, line, width, height)
}

func (t *Table) previewState(value func(string) string, p *config.SemanticPalette) (string, config.Color) {
	check := value("VALID")
	state := value(explorerStatus)
	if state == "" {
		state = value("STATE")
	}
	color := p.Progress
	if c := t.statusColor(explorerStatus, state, p.Progress.Color()); c.Hex() >= 0 {
		color = config.Color(fmt.Sprintf("#%06x", c.Hex()))
	}
	if check != "" {
		color = p.Warning
		if state != render.PhaseRunning {
			color = p.Failure
		}
	}
	if state == "" {
		if ready := value(tableReadyColumn); ready != "" {
			state = "Ready   " + ready
		} else {
			state = value("TYPE")
		}
	}
	return state, color
}

func (t *Table) previewFields(write inspectorWriter, value func(string) string, p *config.SemanticPalette, line, width, height int) {
	fields := 0
	columns := 1
	if width >= 68 {
		columns = 2
	}
	size := (width - 6) / columns
	t.drawInspectorValues(func(_, dx, _ int, c config.Color, strong bool, s string) {
		row := line + fields/columns
		if row >= height-2 {
			return
		}
		start := 3 + fields%columns*size
		if dx == 0 {
			write(row, start, 11, p.Muted, false, strings.ToUpper(s))
			return
		}
		write(row, start+12, size-13, c, strong, s)
		fields++
	}, value, 0, 40, 32)
}

func (t *Table) previewKeys(width int, inspect bool) string {
	keys := "j/k Move   F3/F5 Faults   Esc Back"
	if width >= 66 {
		keys = "j/k Move   F3 Next fault   F5 Previous   Esc Back to list"
	}
	if len(t.explorer.faults) == 0 {
		keys = "j/k Move   Esc Back to list"
	}
	if inspect && width >= 53 {
		keys = "j/k Move   Enter Investigate   Esc Back"
		if width >= 63 && len(t.explorer.faults) > 0 {
			keys = "j/k Move   F3/F5 Faults   Enter Investigate   Esc Back"
		}
	}
	return keys
}
