// SPDX-License-Identifier: Apache-2.0
// Modified for k9+; see NOTICE.

package view

import (
	"fmt"
	"sort"
	"strings"
	"unicode"
	"unicode/utf8"

	"github.com/derailed/k9s/internal/config"
	"github.com/derailed/k9s/internal/ui"
	"github.com/derailed/tcell/v2"
	"github.com/derailed/tview"
	"github.com/mattn/go-runewidth"
)

// documentFrame indexes only the rendered document, never the Kubernetes
// object. All navigation and extra labels live outside the copy/save buffer.
type documentFrame struct {
	sections            []documentSection
	offsets             []int // first wrapped screen row of each source line
	width, height, rows int
	rail, manual, bound bool
	canOutline          bool
	active, lastOffset  int
}

type documentSection struct {
	name string
	line int
}

type documentStatus struct {
	title, subject, mode, query string
	current, matches            int
	full, yaml, words           bool
}

// Tabbed workspaces replace the initial Flex item and own their own layout.
func (d *Details) Draw(screen tcell.Screen) {
	if d.ItemAt(0) != d.text || d.ItemAt(1) != nil {
		d.Flex.Draw(screen)
		return
	}
	d.document.draw(screen, d.Flex, d.text, d.actions, d.app, &documentStatus{
		title: d.title, subject: d.subject, query: d.cmdBuff.GetText(),
		current: d.currentRegion, matches: d.maxRegions, full: d.fullScreen,
		yaml: d.contentType == contentYAML, words: d.contentType == contentInspection,
	})
}

func (v *LiveView) Draw(screen tcell.Screen) {
	state := documentStatus{
		title: v.title, query: v.cmdBuff.GetText(), full: v.fullScreen,
		current: v.currentRegion, matches: v.maxRegions, yaml: true, mode: "Refresh off",
	}
	if v.model != nil {
		state.subject = v.model.GetPath()
	}
	if v.autoRefresh {
		state.mode = "Auto-refresh"
	}
	if v.managedField {
		state.mode = "Managed fields   " + state.mode
	}
	v.document.draw(screen, v.Flex, v.text, v.actions, v.app, &state)
}

// Invalidate the row map when the viewer repaints its source. Scrolling and
// jumping don't reparse large YAML documents.
func (f *documentFrame) invalidate() {
	f.width, f.active, f.lastOffset = 0, 0, -1
	f.sections, f.offsets = nil, nil
}

func (f *documentFrame) bind(actions *ui.KeyActions, text *tview.TextView, app *App) {
	f.bound = true
	for key, name := range map[tcell.Key]string{
		tcell.KeyF3: "Next section", tcell.KeyF5: "Previous section", tcell.KeyF4: "Toggle outline",
	} {
		if _, exists := actions.Get(key); exists {
			continue
		}
		available := func() string {
			if len(f.sections) < 2 {
				return "No additional sections in this document"
			}
			if key == tcell.KeyF4 && !f.canOutline {
				return "Expand the document to show its outline"
			}
			return ""
		}
		action := ui.NewKeyAction(name, func(event *tcell.EventKey) *tcell.EventKey {
			if app.InCmdMode() {
				return event
			}
			if reason := available(); reason != "" {
				app.Flash().Info(reason)
			} else if key == tcell.KeyF4 {
				f.manual, f.rail = true, !f.rail
			} else {
				f.jump(text, key == tcell.KeyF5)
			}
			return nil
		}, false)
		action.Availability = available
		action.Category = ui.ActionNavigate
		actions.Add(key, action)
	}
}

func (f *documentFrame) jump(text *tview.TextView, reverse bool) {
	if len(f.sections) < 2 {
		return
	}
	delta := 1
	if reverse {
		delta = -1
	}
	f.active = (f.active + delta + len(f.sections)) % len(f.sections)
	row := f.offsets[f.sections[f.active].line]
	// Several final headings may share the last viewport. Keep their distinct
	// cursors so repeated jumps still reach each one and wrap correctly.
	f.lastOffset = min(row, max(0, f.rows-f.height))
	text.ScrollTo(f.lastOffset, 0)
}

func (f *documentFrame) draw(screen tcell.Screen, flex *tview.Flex, text *tview.TextView, actions *ui.KeyActions, app *App, state *documentStatus) {
	if !f.bound {
		f.bind(actions, text, app)
	}
	x, y, w, h := flex.GetRect()
	if w <= 0 || h <= 0 {
		return
	}
	compact := state.full || w < 32 || h < 5
	var lines []string
	if f.width == 0 {
		lines = strings.Split(sanitizeEsc(text.GetText(true)), "\n")
		f.outline(lines, state.yaml)
	}
	if !f.manual {
		f.rail = w >= 116 && h >= 12 && len(f.sections) > 1
	}
	f.canOutline = !compact && w >= 64 && h >= 7
	gutter, pad, side := 0, 0, 0
	if !compact {
		gutter, pad = 2, 1
		if f.rail && f.canOutline && len(f.sections) > 1 {
			side = min(34, w/4)
		}
	}
	flex.SetBorder(false).SetBorderPadding(pad, pad, gutter, gutter+side)
	flex.SetRect(x, y, w, h)
	_, _, width, height := flex.GetInnerRect()
	f.height = height
	if width > 0 && f.width != width {
		if lines == nil {
			lines = strings.Split(sanitizeEsc(text.GetText(true)), "\n")
		}
		f.reflow(text, lines, width, state.words)
	}
	flex.Draw(screen)
	if len(f.offsets) == 0 {
		return
	}
	top, _ := text.GetScrollOffset()
	if top != f.lastOffset {
		f.active = max(0, sort.Search(len(f.sections), func(i int) bool {
			return f.offsets[f.sections[i].line] > top
		})-1)
		f.lastOffset = top
	}
	if compact {
		return
	}
	p := app.Styles.Semantic()
	f.drawStatus(screen, &p, state, actions, x, y, w, h, top)
	if side > 0 {
		f.drawOutline(screen, &p, x+w-side, y+1, side)
	}
	f.drawMarkers(screen, &p, x, y+1, top)
}

// Use only headings, never scalar values or nested data keys. YAML blocks,
// kubectl Describe headings and uppercase report headings share this index.
func (f *documentFrame) outline(lines []string, yaml bool) {
	f.sections = []documentSection{{name: "Overview"}}
	for line, raw := range lines {
		name := documentHeading(raw, yaml)
		if name == "" {
			continue
		}
		if line == 0 {
			f.sections[0].name = name
		} else {
			f.sections = append(f.sections, documentSection{name: name, line: line})
		}
	}
}

func documentHeading(raw string, yaml bool) string {
	if raw == "" || raw[0] == ' ' || raw[0] == '\t' || len(raw) > 256 {
		return ""
	}
	key := strings.TrimSpace(raw)
	if yaml {
		if !strings.HasSuffix(key, ":") {
			return ""
		}
		key = strings.TrimSuffix(key, ":")
	} else {
		key, _, _ = strings.Cut(key, " · ")
		key, _, _ = strings.Cut(key, " (")
		if strings.ToUpper(key) != key || strings.ToLower(key) == key {
			return ""
		}
	}
	initial, _ := utf8.DecodeRuneInString(key)
	if len(key) < 2 || len(key) > 64 || strings.Contains(key, ":") || !unicode.IsLetter(initial) {
		return ""
	}
	return key
}

// Match the pinned TextView's byte-width wrapping. In word mode it breaks
// after the last punctuation or space, consuming adjacent trailing spaces.
func documentRows(line string, width int, words bool) int {
	if !words {
		return max(1, (len(line)+width-1)/width)
	}
	rows := 1
	for len(line) > width {
		n := width
		for n < len(line) && strings.IndexByte(" \t\r\f", line[n]) >= 0 {
			n++
		}
		if at := strings.LastIndexAny(line[:n], " \t\r\f,.-:;!?&#+"); at >= 0 {
			n = at + 1
		}
		line = line[n:]
		if line != "" {
			rows++
		}
	}
	return rows
}

func (f *documentFrame) lineAt(row int) int {
	return max(0, sort.SearchInts(f.offsets, row+1)-1)
}

func (f *documentFrame) reflow(text *tview.TextView, lines []string, width int, words bool) {
	row, col := text.GetScrollOffset()
	line := f.lineAt(row)
	resize := f.width != 0 && len(f.offsets) > 0
	f.width, f.rows = width, 0
	f.offsets = f.offsets[:0]
	for _, s := range lines {
		f.offsets = append(f.offsets, f.rows)
		f.rows += documentRows(s, width, words)
	}
	if resize && line < len(f.offsets) {
		text.ScrollTo(f.offsets[line], col)
	}
}

func documentLine(screen tcell.Screen, x, y, w int, bg config.Color) {
	style := tcell.StyleDefault.Background(bg.Color())
	for dx := range w {
		screen.SetContent(x+dx, y, ' ', nil, style)
	}
}

func documentLabel(screen tcell.Screen, x, y, w int, fg, bg config.Color, bold bool, label string) {
	if w <= 0 {
		return
	}
	s := wbText(ui.Truncate(label, w))
	if bold {
		s = "[::b]" + s
	}
	tview.Print(screen, s, x, y, w, tview.AlignLeft, config.ReadableForeground(fg.Color(), bg.Color()))
}

func (f *documentFrame) drawOutline(screen tcell.Screen, p *config.SemanticPalette, x, y, w int) {
	for row := range f.height {
		documentLine(screen, x, y+row, w, p.Panel)
	}
	n := len(f.sections)
	documentLabel(screen, x+1, y, w-2, p.Focus, p.Panel, true, fmt.Sprintf("OUTLINE  %d/%d", f.active+1, n))
	room := f.height - 2
	first := max(0, min(f.active-room/2, n-room))
	for i := first; i < min(n, first+room); i++ {
		s := f.sections[i]
		at := y + 2 + i - first
		fg, bg := p.Text, p.Panel
		if i == f.active {
			fg, bg = p.Focus, p.Selected
			documentLine(screen, x, at, w, bg)
			documentLabel(screen, x+1, at, 1, fg, bg, true, ">")
		}
		line := fmt.Sprint(s.line + 1)
		documentLabel(screen, x+3, at, w-len(line)-5, fg, bg, i == f.active, s.name)
		documentLabel(screen, x+w-len(line)-1, at, len(line), p.Muted, bg, false, line)
	}
}

func (f *documentFrame) drawMarkers(screen tcell.Screen, p *config.SemanticPalette, x, y, top int) {
	if len(f.sections) < 2 {
		return
	}
	first := sort.Search(len(f.sections), func(i int) bool {
		return f.offsets[f.sections[i].line] >= top
	})
	for i := first; i < len(f.sections); i++ {
		offset := f.offsets[f.sections[i].line] - top
		if offset >= f.height {
			break
		}
		marker, fg := "|", p.Muted
		if i == f.active {
			marker, fg = ">", p.Focus
		}
		documentLabel(screen, x, y+offset, 1, fg, p.Canvas, true, marker)
	}
}

func (f *documentFrame) drawStatus(screen tcell.Screen, p *config.SemanticPalette, state *documentStatus, actions *ui.KeyActions, x, y, w, h, top int) {
	documentLine(screen, x, y, w, p.Panel)
	bottom := y + h - 1
	documentLine(screen, x, bottom, w, p.Panel)
	title := state.title
	if title == "" {
		title = "Document"
	}
	name := min(runewidth.StringWidth(title), w/2)
	documentLabel(screen, x+1, y, name, p.Focus, p.Panel, true, title)
	remaining := w - name - 4
	if mode := len(state.mode); mode > 0 && remaining >= mode+22 {
		documentLabel(screen, x+w-mode-1, y, mode, p.Muted, p.Panel, false, state.mode)
		remaining -= mode + 2
	}
	documentLabel(screen, x+name+3, y, remaining, p.Text, p.Panel, true, state.subject)
	through := f.lineAt(top+f.height-1) + 1
	rangeLabel := fmt.Sprintf("L%d-%d / %d", f.lineAt(top)+1, through, len(f.offsets))
	documentLabel(screen, x+w-len(rangeLabel)-1, bottom, len(rangeLabel), p.Muted, p.Panel, false, rangeLabel)
	room := w - len(rangeLabel) - 4
	if state.query != "" {
		count := "No matches"
		fg := p.Warning
		if state.matches > 0 {
			count, fg = fmt.Sprintf("Match %d/%d", state.current+1, state.matches), p.Focus
		}
		if next, ok := actions.Get(ui.KeyN); ok && next.Description == "Next Match" && state.matches > 0 && room >= len(count)+25 {
			count += "   n/N Next/prev"
		}
		documentLabel(screen, x+1, bottom, room, fg, p.Panel, true, count+"   / "+state.query)
		return
	}
	hint := "/ Search   PgUp/PgDn Scroll"
	if len(f.sections) > 1 {
		hint = "F3/F5 Sections"
		if f.canOutline {
			hint += "   F4 Outline"
		}
		if room >= len(hint)+11 {
			hint += "   / Search"
		}
	}
	documentLabel(screen, x+1, bottom, room, p.Focus, p.Panel, false, hint)
	if len(f.sections) > 1 {
		documentLabel(screen, x+len(hint)+4, bottom, room-len(hint)-3, p.Category, p.Panel, true, f.sections[f.active].name)
	}
}
