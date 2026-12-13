// SPDX-License-Identifier: Apache-2.0
// Modified for k9+; see NOTICE.

package ui

import (
	"fmt"
	"sort"
	"strings"

	"github.com/derailed/k9s/internal/config"
	"github.com/derailed/tcell/v2"
	"github.com/derailed/tview"
)

// Shrink the map before sacrificing the rows the operator is working on.
func (b *podBoard) size(width, height int) int {
	b.height = 0
	if width >= 64 && height >= 14 && b.stats.total > 0 {
		b.height = 4
		if height >= 19 && b.placement && b.health {
			b.height = 6 + min(7, len(b.nodes), height-16)
		}
	}
	return b.height
}

type boardTile struct {
	title, detail string
	filled        int
	color         config.Color
}

func (t *Table) drawPodBoard(sc tcell.Screen, x, y, width, selected int) {
	b := t.explorer.board
	if b == nil || b.height == 0 || b.stats.total == 0 {
		return
	}
	b.hits = b.hits[:0]
	p, s := t.styles.Semantic(), b.stats
	coverage := func(n int) string { return fmt.Sprintf("%d/%d sampled", n, s.total) }
	restart := fmt.Sprintf("%d restarts", s.restarts)
	affected := fmt.Sprintf("%d affected", s.restarted)
	if s.restarts == 1 {
		restart = "1 restart"
	}
	if s.restartSamples < s.total {
		affected = coverage(s.restartSamples)
	}
	if s.restartSamples == 0 {
		restart = "n/a restarts"
	}
	ready := boardTile{"n/a ready", "Checks missing", 0, p.Muted}
	if b.health {
		ready = boardTile{fmt.Sprintf("%d/%d ready", s.ready, s.total), fmt.Sprintf("%d%% ready", s.ready*100/s.total), s.ready, p.Healthy}
		if s.flagged > 0 {
			ready.detail = fmt.Sprintf("%d flagged", s.flagged)
		}
	}
	tiles := []boardTile{
		ready,
		{restart, affected, s.restarted, p.Warning},
		{s.cpu.value("m") + " CPU", coverage(s.cpu.n), s.cpu.n, p.Progress},
		{s.memory.value("Mi") + " memory", coverage(s.memory.n), s.memory.n, p.Category},
	}
	for i, tile := range tiles {
		start, end := i*width/len(tiles), (i+1)*width/len(tiles)
		t.drawBoardTile(sc, x+start, y, end-start-1, tile)
	}
	if b.height > 4 {
		t.drawPlacement(sc, x, y+4, width-1, selected)
	}
}

func (t *Table) drawBoardTile(sc tcell.Screen, x, y, w int, tile boardTile) {
	p := t.styles.Semantic()
	bg := p.Panel.Color()
	for i := range 3 {
		washLine(sc, x, y+i, w, bg)
	}
	fg := config.ReadableForeground(tile.color.Color(), bg)
	tview.Print(sc, "[::b]"+Truncate(tile.title, w-2), x+1, y, w-2, tview.AlignLeft, fg)
	tview.Print(sc, Truncate(tile.detail, w-2), x+1, y+1, w-2, tview.AlignLeft, config.ReadableForeground(p.Muted.Color(), bg))
	total := t.explorer.board.stats.total
	filled := tile.filled * (w - 2) / total
	if tile.filled > 0 {
		filled = max(1, filled)
	}
	bar, empty := '━', '─'
	if t.noIcon {
		bar, empty = '=', '-'
	}
	tview.Print(sc, strings.Repeat(string(empty), w-2), x+1, y+2, w-2, tview.AlignLeft, p.Selected.Color())
	tview.Print(sc, strings.Repeat(string(bar), filled), x+1, y+2, filled, tview.AlignLeft, fg)
}

func (t *Table) drawPlacement(sc tcell.Screen, x, y, w, selected int) {
	b, p := t.explorer.board, t.styles.Semantic()
	rows := min(b.height-6, len(b.nodes))
	active := b.laneFor(selected)
	start := min(max(0, active-rows/2), max(0, len(b.nodes)-rows))
	nameWidth := min(24, max(15, w/5))
	end := x + w
	label := "PLACEMENT"
	if len(b.nodes) > rows {
		label += fmt.Sprintf(" %d/%d", active+1, len(b.nodes))
	}
	tview.Print(sc, "[::b]"+label, x, y, nameWidth, tview.AlignLeft, p.Focus.Color())
	tview.Print(sc, "PODS   ! flagged", x+nameWidth, y, w-nameWidth-31, tview.AlignLeft, p.Muted.Color())
	tview.Print(sc, " READY   FLAGS     CPU      MEM", end-31, y, 31, tview.AlignLeft, p.Muted.Color())
	for i, lane := range b.nodes[start : start+rows] {
		row := y + 1 + i
		fg := p.Text.Color()
		name := lane.name
		if name == "" {
			name = "Unassigned"
		}
		prefix := "  "
		if start+i == active {
			washLine(sc, x, row, w, p.Panel.Color())
			prefix = "> "
			fg = p.Focus.Color()
		}
		tview.Print(sc, prefix+tview.Escape(fitResourceName(name, nameWidth-3)), x, row, nameWidth, tview.AlignLeft, fg)
		t.drawLanePods(sc, x+nameWidth, row, w-nameWidth-32, selected, lane)
		b.hits = append(b.hits, podHit{x, x + nameWidth - 1, row, lane.target()})
		tview.Print(sc, fmt.Sprintf("%d/%d", lane.ready, lane.total), end-32, row, 7, tview.AlignRight, fg)
		flagColor := p.Muted.Color()
		if lane.flagged > 0 {
			flagColor = p.Warning.Color()
		}
		tview.Print(sc, fmt.Sprint(lane.flagged), end-24, row, 7, tview.AlignRight, flagColor)
		tview.Print(sc, lane.cpu.value("m"), end-16, row, 7, tview.AlignRight, p.Progress.Color())
		tview.Print(sc, lane.memory.value("Mi"), end-8, row, 8, tview.AlignRight, p.Category.Color())
	}
}

// In dense lanes one cell can represent several rows. Any flag wins the
// cell, so an isolated failure cannot disappear between healthy neighbors.
func (t *Table) drawLanePods(sc tcell.Screen, x, y, w, selected int, lane *podLane) {
	p, b, rows := t.styles.Semantic(), t.explorer.board, lane.rows
	pos := sort.SearchInts(rows, selected)
	step := 1
	if len(rows) <= w/2 {
		step = 2
	}
	cells := min(len(rows), w/step)
	for i := range cells {
		first, last := i*len(rows)/cells, (i+1)*len(rows)/cells
		ch, col := '■', p.Healthy
		if t.noIcon {
			ch = '.'
		}
		target := rows[first]
		j := sort.SearchInts(lane.faults, target)
		if j < len(lane.faults) && lane.faults[j] <= rows[last-1] {
			ch, col, target = '!', p.Failure, lane.faults[j]
		}
		b.hits = append(b.hits, podHit{x + i*step, x + i*step, y, target})
		bg := p.Canvas
		if pos < len(rows) && rows[pos] == selected {
			bg = p.Panel
		}
		style := tcell.StyleDefault.Foreground(col.Color()).Background(bg.Color()).Bold(true)
		if pos >= first && pos < last && rows[pos] == selected {
			style = style.Reverse(true)
		}
		sc.SetContent(x+i*step, y, ch, nil, style)
	}
}

func (t *Table) drawPodChanges(write inspectorWriter, top, w, h int) {
	board := t.explorer.board
	if board == nil || board.height == 0 || h-top < 4 {
		return
	}
	p := t.styles.Semantic()
	write(top, 0, w, p.Focus, true, "RECENT CHANGES")
	if len(board.changes) == 0 {
		write(top+1, 0, w, p.Muted, false, "Watching current results")
		return
	}
	for i, change := range board.changes {
		line := top + 1 + 2*i
		if line+1 >= h {
			break
		}
		fg := p.Text
		if change.flagged {
			fg = p.Warning
		}
		write(line, 0, 8, p.Muted, false, change.at)
		write(line, 10, w-10, p.Text, true, fitResourceName(change.id, w-10))
		text := change.text
		if t.noIcon {
			text = strings.ReplaceAll(text, "→", "->")
		}
		write(line+1, 2, w-2, fg, false, text)
	}
}
