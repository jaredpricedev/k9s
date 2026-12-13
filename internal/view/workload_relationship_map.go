// SPDX-License-Identifier: Apache-2.0
// Modified for k9+; see NOTICE.

package view

import (
	"fmt"
	"strings"

	"github.com/derailed/k9s/internal/client"
	"github.com/derailed/k9s/internal/config"
	"github.com/derailed/k9s/internal/logstream"
	"github.com/derailed/k9s/internal/ui"
	"github.com/derailed/tcell/v2"
	"github.com/derailed/tview"
	"github.com/mattn/go-runewidth"
)

const relationshipCoverage = "Coverage"

// A single-hop outline of the captured references. Filtering it never runs
// discovery again or promotes a label match to an endpoint or traffic claim.
type relationshipMap struct {
	styles                  *config.Styles
	source                  string
	refs                    []inspectionReference
	groups                  []string
	tab, notes              int
	pendingRow, page, pages int
	visible                 []int // list row -> original reference index, including UID
}

func (*relatedPicker) CompactWorkspace() bool { return true }

func relationshipText(text string) string {
	return strings.Join(strings.Fields(logstream.SafeText(text)), " ")
}

func relationshipGroup(item *inspectionReference) string {
	if item.notice != "" {
		return relationshipCoverage
	}
	return item.ref.Kind
}

func (p *relatedPicker) setRelationships(styles *config.Styles, source string, refs []inspectionReference) {
	m := &relationshipMap{styles: styles, source: relationshipText(source), refs: refs, groups: []string{"All"}}
	p.outline = m
	seen := map[string]bool{}
	for i := range refs {
		group := relationshipGroup(&refs[i])
		if refs[i].notice != "" {
			m.notes++
			continue
		}
		if !seen[group] {
			seen[group] = true
			m.groups = append(m.groups, group)
		}
	}
	if m.notes > 0 {
		m.groups = append(m.groups, relationshipCoverage)
	}
	previous := p.GetInputCapture()
	p.SetInputCapture(func(e *tcell.EventKey) *tcell.EventKey {
		switch {
		case e.Key() == tcell.KeyTab:
			p.selectGroup(m.tab + 1)
		case e.Key() == tcell.KeyBacktab:
			p.selectGroup(m.tab - 1)
		case e.Rune() == 'a':
			p.selectGroup(0)
		case e.Rune() == 'c' && m.notes > 0:
			p.selectGroup(len(m.groups) - 1)
		case e.Rune() == 'p':
			m.page = max(0, m.page-1)
		case e.Rune() == 'n':
			m.page = max(0, min(m.pages-1, m.page+1))
		case e.Rune() == 'j':
			return tcell.NewEventKey(tcell.KeyDown, 0, tcell.ModNone)
		case e.Rune() == 'k':
			return tcell.NewEventKey(tcell.KeyUp, 0, tcell.ModNone)
		default:
			if previous != nil {
				return previous(e)
			}
			return e
		}
		return nil
	})
	p.SetTitleAlign(tview.AlignLeft)
	p.SetHighlightFullLine(true)
	p.SetChangedFunc(func(row int, _, _ string, _ rune) {
		m.page = 0
		if m.pendingRow != row {
			p.cancelJump()
		}
	})
	p.selectGroup(0)
}

func (p *relatedPicker) cancelJump() {
	if p.cancel != nil {
		p.generation++
		p.cancel()
		p.cancel = nil
	}
}

func (p *relatedPicker) selectGroup(tab int) {
	p.cancelJump()
	m := p.outline
	m.tab = (tab + len(m.groups)) % len(m.groups)
	m.visible = m.visible[:0]
	m.page = 0
	p.Clear()
	p.SetOffset(0, 0)
	for i := range m.refs {
		item := &m.refs[i]
		group := relationshipGroup(item)
		if m.tab != 0 && group != m.groups[m.tab] {
			continue
		}
		m.visible = append(m.visible, i)
		line := "+- " + fmt.Sprintf("%-15s", relationshipText(group)) + " " + relationshipText(client.FQN(item.ref.Namespace, item.ref.Name))
		if item.notice != "" {
			line = "!  " + relationshipText(item.notice)
		}
		p.AddItem("  "+tview.Escape(line), "", 0, nil)
	}
}

func (p *relatedPicker) refAt(row int) *inspectionReference {
	m := p.outline
	if m == nil || row < 0 || row >= len(m.visible) {
		return nil
	}
	return &m.refs[m.visible[row]]
}

func (p *relatedPicker) Draw(sc tcell.Screen) {
	m := p.outline
	x, y, w, h := p.GetRect()
	if m == nil || h < 3 || w < 12 {
		p.List.Draw(sc)
		return
	}
	colors := m.styles.Semantic()
	bg := colors.Canvas.Color()
	p.SetBackgroundColor(bg)
	p.SetMainTextColor(config.ReadableForeground(colors.Text.Color(), bg))
	p.SetSelectedBackgroundColor(colors.Selected.Color())
	p.SetSelectedTextColor(config.ReadableForeground(colors.Text.Color(), colors.Selected.Color()))
	p.SetTitleColor(colors.Focus.Color())
	p.SetBorderFocusColor(colors.Focus.Color())
	p.SetBorderColor(colors.Muted.Color())
	p.SetTitle(fmt.Sprintf(" Related resources   Links %d   Notes %d ", len(m.refs)-m.notes, m.notes))
	top, bottom := 2, min(6, h/3)
	if h < 10 {
		top, bottom = 0, min(1, h-3)
	}
	p.SetBorderPadding(top, bottom, 1, 1)
	p.List.Draw(sc)
	offset, _ := p.GetOffset()
	selected := p.GetCurrentItem() - offset
	if selected >= 0 && selected < h-top-bottom-2 {
		tview.Print(sc, ">", x+2, y+1+top+selected, 1, tview.AlignLeft, config.ReadableForeground(colors.Focus.Color(), colors.Selected.Color()))
	}
	x, w = x+2, w-4
	write := func(row int, text string, color config.Color) {
		tview.Print(sc, tview.Escape(ui.Truncate(text, w)), x, y+row, w, tview.AlignLeft, config.ReadableForeground(color.Color(), bg))
	}
	if top > 0 {
		write(1, "Source  "+m.source, colors.Text)
		filter := fmt.Sprintf("%s (%d)   Tab kind   a all", m.groups[m.tab], len(m.visible))
		if m.notes > 0 {
			filter += "   c coverage"
		}
		write(2, filter+"   |   References only", colors.Focus)
	}
	if bottom == 0 {
		return
	}
	guide := "Enter check & open   Esc back"
	item := p.refAt(p.GetCurrentItem())
	if item != nil && bottom > 1 {
		guide = p.drawEvidence(item, bottom, w, h-bottom-1, write, &colors)
	}
	write(h-2, guide, colors.Focus)
}

func (p *relatedPicker) drawEvidence(item *inspectionReference, height, width, first int,
	write func(int, string, config.Color), colors *config.SemanticPalette) string {
	m := p.outline
	detail := item.reason
	title := item.ref.Kind + " " + client.FQN(item.ref.Namespace, item.ref.Name)
	heading := colors.Category
	guide := "Enter check & open   Esc back"
	switch {
	case item.notice != "":
		title, detail, heading = "Coverage note", item.notice, colors.Warning
		guide = "a all references   Esc back"
	case item.uid == "":
		title += "   UID unknown (name reference)"
		heading = colors.Warning
	default:
		title += "   UID " + string(item.uid)
	}
	lines := strings.Split(runewidth.Wrap(relationshipText(title), width), "\n")
	titleLines := len(lines)
	if detail != "" {
		lines = append(lines, strings.Split(runewidth.Wrap(relationshipText(detail), width), "\n")...)
	}
	size := height - 1
	m.pages = (len(lines) + size - 1) / size
	m.page = min(m.page, m.pages-1)
	if m.pages > 1 {
		guide = fmt.Sprintf("n/p detail %d/%d   ", m.page+1, m.pages) + guide
	}
	start := m.page * size
	for i := start; i < min(start+size, len(lines)); i++ {
		color := colors.Text
		if i < titleLines {
			color = heading
		}
		write(first+i-start, lines[i], color)
	}
	return guide
}
