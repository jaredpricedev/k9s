// SPDX-License-Identifier: Apache-2.0
// Modified for k9+; see NOTICE.

package ui

import (
	"fmt"
	"strings"

	"github.com/derailed/k9s/internal/config"
	"github.com/derailed/k9s/internal/model1"
	"github.com/derailed/tcell/v2"
	"github.com/derailed/tview"
	"github.com/mattn/go-runewidth"
)

// ExplorerLayout is safe to keep after closing a watch. It contains neither
// model data nor marks. The filter and selected UID belong to the caller.
type ExplorerLayout struct {
	sort                                         model1.SortColumn
	manual, wide, faults, board, automatic, open bool
}

func (t *Table) ExplorerLayout() ExplorerLayout {
	e := &t.explorer
	return ExplorerLayout{t.getSortCol(), t.getMSort(), t.wide, t.toast, e.board != nil, e.automatic, e.open}
}

// RestoreExplorerLayout runs on a new, initialized table before its first draw.
func (t *Table) RestoreExplorerLayout(l ExplorerLayout) {
	t.setSortCol(l.sort)
	t.setMSort(l.manual)
	t.wide, t.toast = l.wide, l.faults
	t.explorer.open, t.explorer.automatic = l.open, l.automatic
	if l.board != (t.explorer.board != nil) {
		t.TogglePodBoard()
	}
}

// The strip shares the explorer's original two-line heading. The view owns
// navigation and resolves the current set of tabs on each draw.
func (t *Table) SetResourceTabs(labels func() ([]string, int), activate func(int)) {
	t.explorer.tabs = labels
	t.explorer.activate = activate
}

func (t *Table) drawTabs(sc tcell.Screen, x, y, w int) bool {
	e := &t.explorer
	e.tabsHit = nil
	if e.tabs == nil || w < 40 {
		return false
	}
	labels, active := e.tabs()
	if active < 0 || active >= len(labels) {
		return false
	}
	p := t.styles.Semantic()
	hint := ". Quick look"
	if len(labels) > 1 && w >= 64 {
		hint = "Tab Next  ^X Close  " + hint
	}
	add := "+ New tab"
	if len(labels) > 1 && w < 89 {
		add = "+ Tab"
	}
	available := w - len(hint) - len(add) - 7
	width := max(9, min(26, available/len(labels)))
	visible := min(len(labels), max(1, available/width))
	start := min(len(labels)-visible, max(0, active-visible/2))
	pos := x + 1
	for i := start; i < start+visible; i++ {
		bg, fg := p.Panel, p.Muted
		if i == active {
			bg, fg = p.Focus, p.Canvas
		}
		budget := available - 9*(start+visible-i-1)
		name := Truncate(explorerText(labels[i]), min(budget, 26)-3)
		if i == active {
			name = "> " + Truncate(explorerText(labels[i]), min(budget, 26)-5)
		}
		size := runewidth.StringWidth(name) + 2
		paintLabel(sc, pos, y, size, name, fg, bg)
		e.tabsHit = append(e.tabsHit, podHit{pos, pos + size - 1, y, i})
		pos += size + 1
		available -= size + 1
	}
	paintLabel(sc, pos, y, len(add)+2, add, p.Category, p.Panel)
	e.tabsHit = append(e.tabsHit, podHit{pos, pos + len(add) + 1, y, -1})
	tview.Print(sc, "[::b]"+hint, x+w-len(hint)-2, y, len(hint), tview.AlignLeft, p.Focus.Color())
	if len(hint) > 12 {
		left := x + w - len(hint) - 2
		e.tabsHit = append(e.tabsHit, podHit{left, left + 7, y, (active + 1) % len(labels)}, podHit{left + 10, left + 17, y, -3})
	}
	e.tabsHit = append(e.tabsHit, podHit{x + w - 14, x + w - 3, y, -2})
	return true
}

func paintLabel(sc tcell.Screen, x, y, width int, label string, fg, bg config.Color) {
	style := tcell.StyleDefault.Background(bg.Color())
	for i := range width {
		sc.SetContent(x+i, y, ' ', nil, style)
	}
	tview.Print(sc, "[::b]"+tview.Escape(label), x, y, width, tview.AlignCenter, config.ReadableForeground(fg.Color(), bg.Color()))
}

// Keep the mnemonic distinct from its description even in a narrow terminal.
func keyGuide(s string, p *config.SemanticPalette) string {
	parts := strings.Split(s, "   ")
	for i, part := range parts {
		key, desc, _ := strings.Cut(part, " ")
		parts[i] = fmt.Sprintf("[%s::b]%s[%s::-] %s", p.Focus, key, p.Muted, desc)
	}
	return strings.Join(parts, "   ")
}
