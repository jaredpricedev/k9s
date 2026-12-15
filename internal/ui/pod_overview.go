// SPDX-License-Identifier: Apache-2.0
// Modified for k9+; see NOTICE.

package ui

import (
	"fmt"
	"sort"

	"github.com/derailed/k9s/internal/config"
	"github.com/derailed/tcell/v2"
	"github.com/derailed/tview"
)

// A fixed-height overview keeps the first page stable as Pods move between
// nodes. F7 and row navigation scroll the placement window with the cursor.
func (t *Table) drawPodOverview(sc tcell.Screen, x, y, w, selected int, tiles []boardTile) {
	p, b := t.styles.Semantic(), t.explorer.board
	split := min(42, max(35, w*4/10))
	s := &b.stats
	for i := range 7 {
		washLine(sc, x, y+i, split-1, p.Panel.Color())
		washLine(sc, x+split, y+i, w-split, p.Panel.Color())
	}
	Gauge(sc, x+1, y, s.ready, s.total, p.Healthy, p.Selected, p.Panel, p.Text)
	statLabel := func(row int, label string, color config.Color, strong bool) {
		style := ""
		if strong {
			style = "[::b]"
		}
		tview.Print(sc, style+Truncate(label, split-19), x+17, y+row, split-19, tview.AlignLeft, config.ReadableForeground(color.Color(), p.Panel.Color()))
	}
	statLabel(0, "READINESS", p.Muted, true)
	statLabel(1, tiles[0].title, p.Text, true)
	restartColor := p.Muted
	if s.restarts > 0 {
		restartColor = p.Warning
	}
	statLabel(2, tiles[1].title, restartColor, s.restarts > 0)
	if s.restartSamples < s.total {
		statLabel(3, tiles[1].detail, p.Muted, false)
	}
	statLabel(4, tiles[2].title, p.Progress, true)
	statLabel(5, tiles[3].title, p.Category, true)
	coverage := tiles[2].detail
	if s.cpu.n != s.memory.n {
		coverage = fmt.Sprintf("%d CPU · %d MEM", s.cpu.n, s.memory.n)
	}
	if s.cpu.n+s.memory.n == 0 {
		coverage = "No usage samples"
	}
	statLabel(6, coverage, p.Muted, false)
	w -= split
	x += split
	active := b.laneFor(selected)
	start := min(max(0, active-2), max(0, len(b.nodes)-5))
	title := "PLACEMENT"
	if len(b.nodes) > 5 {
		title += fmt.Sprintf(" %d/%d", max(1, active+1), len(b.nodes))
	}
	tview.Print(sc, "[::b]"+title, x+2, y, w-20, tview.AlignLeft, p.Category.Color())
	tview.Print(sc, "Pods    Ready", x+w-16, y, 14, tview.AlignRight, p.Muted.Color())
	nameWidth := min(23, max(13, w/3))
	for i, lane := range b.nodes[start:min(start+5, len(b.nodes))] {
		row := y + 1 + i
		fg, bg := p.Text, p.Panel
		name := lane.name
		if name == "" {
			name = "Unassigned"
		}
		prefix := laneIndent
		if start+i == active {
			prefix = "> "
			fg, bg = p.Focus, p.Selected
			washLine(sc, x, row, w, bg.Color())
		}
		tview.Print(sc, prefix+tview.Escape(fitResourceName(name, nameWidth-2)), x, row, nameWidth, tview.AlignLeft, config.ReadableForeground(fg.Color(), bg.Color()))
		b.hits = append(b.hits, podHit{x, x + nameWidth - 1, row, lane.target()})
		t.drawPodCells(sc, x+nameWidth+1, row, w-nameWidth-17, selected, lane, bg)
		tview.Print(sc, fmt.Sprint(lane.total), x+w-17, row, 6, tview.AlignRight, p.Muted.Color())
		if lane.flagged > 0 {
			fg = p.Warning
		}
		tview.Print(sc, fmt.Sprintf("%d/%d", lane.ready, lane.total), x+w-10, row, 8, tview.AlignRight, fg.Color())
	}
	tview.Print(sc, "■ ready", x+2, y+6, 7, tview.AlignLeft, p.Healthy.Color())
	tview.Print(sc, "! flagged", x+13, y+6, 9, tview.AlignLeft, p.Failure.Color())
	tview.Print(sc, "· other", x+26, y+6, 7, tview.AlignLeft, p.Muted.Color())
}

// Bins are in table order. Isolated faults win their bin. Completed and
// unknown Pods must not appear green simply because they have no VALID error.
func (t *Table) drawPodCells(sc tcell.Screen, x, y, w, selected int, lane *podLane, bg config.Color) {
	p, b, rows := t.styles.Semantic(), t.explorer.board, lane.rows
	step := 1
	if len(rows) <= w/2 {
		step = 2
	}
	cells := min(len(rows), w/step)
	pos := sort.SearchInts(rows, selected)
	for i := range cells {
		first, last := i*len(rows)/cells, (i+1)*len(rows)/cells
		target := rows[first]
		ch, color := '■', p.Healthy
		if j := sort.SearchInts(lane.faults, target); j < len(lane.faults) && lane.faults[j] <= rows[last-1] {
			ch, color, target = '!', p.Failure, lane.faults[j]
		} else if j := sort.SearchInts(lane.other, target); j < len(lane.other) && lane.other[j] <= rows[last-1] {
			ch, color, target = '·', p.Muted, lane.other[j]
		}
		if t.noIcon {
			switch ch {
			case '■':
				ch = '.'
			case '·':
				ch = '-'
			}
		}
		style := tcell.StyleDefault.Foreground(color.Color()).Background(bg.Color()).Bold(true)
		if pos >= first && pos < last && rows[pos] == selected {
			style = style.Reverse(true)
		}
		left := x + i*step
		sc.SetContent(left, y, ch, nil, style)
		b.hits = append(b.hits, podHit{left, left + step - 1, y, target})
	}
}
