// SPDX-License-Identifier: Apache-2.0
// Modified for k9+; see NOTICE.

package ui

import (
	"fmt"
	"sort"
	"strconv"
	"strings"

	"github.com/derailed/k9s/internal/client"
	"github.com/derailed/k9s/internal/config"
	"github.com/derailed/k9s/internal/logstream"
	"github.com/derailed/k9s/internal/model1"
	"github.com/derailed/tcell/v2"
	"github.com/derailed/tview"
	"github.com/mattn/go-runewidth"
)

const explorerStatus = "STATUS"

// The explorer is opt-in for resource browsers. Help, custom pickers and
// embedded tables keep their own presentation and selection semantics.
type explorer struct {
	board                    *podBoard
	glance                   func() (string, []string)
	enabled, automatic, open bool
	hasChecks, loadFailed    bool
	faults                   []int // one-based indexes in the sorted, rendered projection
	side, below              int
}

func (t *Table) EnableExplorer() {
	t.explorer = explorer{enabled: true, automatic: true}
	t.SetBorder(false)
}

// MouseHandler handles clicks in the board before tview turns table padding
// into a row number. Report them as consumed so the application redraws the
// new selection immediately, even if no new watch event arrives.
func (t *Table) MouseHandler() func(tview.MouseAction, *tcell.EventMouse, func(tview.Primitive)) (bool, tview.Primitive) {
	fallback := t.SelectTable.MouseHandler()
	return func(action tview.MouseAction, event *tcell.EventMouse, focus func(tview.Primitive)) (bool, tview.Primitive) {
		x, y := event.Position()
		if !t.explorer.enabled || action != tview.MouseLeftClick || !t.InRect(x, y) {
			return fallback(action, event, focus)
		}
		left, top, w, h := t.GetInnerRect()
		if x >= left && x < left+w && y > top && y < top+h {
			return fallback(action, event, focus)
		}
		if b := t.explorer.board; b != nil && b.height > 4 {
			for _, hit := range b.hits {
				if y == hit.y && x >= hit.left && x <= hit.right {
					t.Select(hit.row, 0)
					break
				}
			}
		}
		return true, nil
	}
}

type podHit struct{ left, right, y, row int }

func (t *Table) SetLoadFailed(failed bool) {
	t.explorer.loadFailed = failed
}

func (t *Table) InspectorAvailability() string {
	_, _, w, h := t.GetRect()
	if w < 42 || h < 12 {
		return "Inspector needs 42 columns and 12 content rows"
	}
	return ""
}

// ToggleInspector changes this browser's preference, including across resizes.
func (t *Table) ToggleInspector() {
	e := &t.explorer
	e.open, e.automatic = e.side+e.below == 0, false
}

func (t *Table) prepareExplorer() {
	x, y, w, h := t.GetRect()
	e := &t.explorer
	e.side, e.below = 0, 0
	if e.glance != nil && w >= 42 && h >= 12 {
		e.below = min(9, h/2)
	} else if (e.automatic && !t.wide || e.open) && w >= 120 && h >= 16 {
		e.side = min(46, w/3)
	} else if e.open && h >= 12 && w >= 42 {
		e.below = min(9, h/2)
	}
	extra := 0
	if e.board != nil {
		extra = e.board.size(w-e.side-3, h-e.below)
	}
	t.SetBorderPadding(min(2, h/5)+extra, min(1, h/5)+e.below, 2, 2+e.side)
	// Reset tview's cached inner rect before column fitting and hit testing.
	t.SetRect(x, y, w, h)
}

func (t *Table) FaultAvailability() string {
	if !t.explorer.hasChecks {
		return "This table has no fault checks"
	}
	if len(t.explorer.faults) == 0 {
		return "No faults in the current results"
	}
	return ""
}

// MarkCounts compares marks against the exact projection on screen, including
// faults-only mode and a previous valid query retained during filter editing.
func (t *Table) MarkCounts() (marked, hidden int) {
	for path := range t.marks {
		if t.renderedFilter != nil {
			if _, found := t.renderedFilter.FindRow(path); found {
				continue
			}
		}
		hidden++
	}
	return t.marks.Len(), hidden
}

func (t *Table) MarkSummary() string {
	marked, hidden := t.MarkCounts()
	if marked == 0 {
		return ""
	}
	summary := fmt.Sprintf("%d marked", marked)
	if hidden > 0 {
		summary += fmt.Sprintf(" (%d hidden)", hidden)
	}
	return summary
}

// JumpFault follows the same VALID field as Ctrl-Z without modifying the query,
// the sort order, the selection's marks or the rows under investigation.
func (t *Table) JumpFault(reverse bool) {
	rows := t.explorer.faults
	if len(rows) == 0 {
		return
	}
	current := t.GetSelectedRowIndex()
	i := sort.SearchInts(rows, current+1)
	if reverse {
		i = sort.SearchInts(rows, current) - 1 + len(rows)
	}
	t.Select(rows[i%len(rows)], 0)
}

func (t *Table) drawExplorer(sc tcell.Screen) {
	x, y, w, h := t.GetRect()
	if h < 5 || w < 10 {
		return
	}
	e, p := &t.explorer, t.styles.Semantic()
	main := w - e.side
	left, top, _, rows := t.GetInnerRect()
	selected := t.GetSelectedRowIndex()
	count := max(0, t.GetRowCount()-1)
	offset, _ := t.GetOffset()
	// Keep the entire header and cursor visually continuous through gaps
	// between right-aligned numeric columns and the end of the viewport.
	if t.GetRowCount() > 0 {
		washLine(sc, x, top, main, p.Panel.Color())
	}
	if selected > offset && selected <= count && selected-offset < rows {
		washLine(sc, x, top+selected-offset, main, p.Selected.Color())
	}
	t.drawExplorerTitle(sc, x, y, main, count, selected)
	t.drawDiscovery(sc, x, y, main, h)
	t.drawPodBoard(sc, x+1, y+2, main-2, selected)
	if count == 0 && rows >= 4 {
		message, tip := "No resources in this view", ": command    F2 destination"
		switch {
		case e.loadFailed:
			message, tip = "Resource list unavailable", "Ctrl-R  Retry    F2  Destination"
		case t.renderedFilter == nil:
			message, tip = "Waiting for the first observation…", ""
		case t.toast:
			message, tip = "No faults in this view", "Ctrl-Z  Show all rows"
		case t.CommittedFilter() != "":
			message, tip = "No matches", "/  Edit filter    Esc  Clear filter"
		}
		tview.Print(sc, "[::b]"+message, left, top+rows/2, main-4, tview.AlignCenter, p.Text.Color())
		tview.Print(sc, tip, left, top+rows/2+1, main-4, tview.AlignCenter, p.Muted.Color())
	}
	footer := y + h - 1 - e.below
	position := fmt.Sprintf("%d / %d", min(max(0, selected), count), count)
	if t.wide {
		position += "  WIDE"
	}
	tview.Print(sc, position, left, footer, main-4, tview.AlignRight, p.Muted.Color())
	room := main - 6 - len(position)
	tview.Print(sc, t.explorerHint(room), left, footer, room, tview.AlignLeft, p.Focus.Color())
	if e.side > 0 {
		t.drawInspector(sc, x+main, y, e.side, h)
	} else if e.below > 0 && e.glance != nil {
		t.drawGlance(sc, x, footer+1, w, e.below)
	} else if e.below > 0 {
		t.drawInspector(sc, x, footer+1, w, e.below)
	}
}

func (t *Table) explorerHint(room int) string {
	e := &t.explorer
	hint := "F4 Inspector"
	if t.InspectorAvailability() != "" {
		hint = "F4 Needs space"
	} else if e.glance != nil {
		hint = "F4 Inspector"
	} else if e.side+e.below > 0 {
		hint = "F4 Hide inspector"
	}
	extra := []string{}
	if e.board != nil {
		extra = append(extra, hint)
		hint = "F6 Table"
		if e.board.height == 0 && e.board.stats.total > 0 {
			hint += "   Enlarge for board"
		} else if len(e.board.nodes) > 1 {
			hint += "   F7 Next node"
		}
	} else if t.isPodTable() {
		extra = append(extra, "F6 Pod board")
	}
	if e.hasChecks {
		extra = append([]string{"F3 Next fault"}, extra...)
		extra = append(extra, "F5 Previous", "Ctrl-Z Faults")
	}
	for _, item := range extra {
		if room >= len(hint)+len(item)+3 {
			hint += "   " + item
		}
	}
	return hint
}

func (t *Table) isPodTable() bool {
	return t.gvr != nil && t.gvr.String() == client.PodGVR.String()
}

func (t *Table) drawExplorerTitle(sc tcell.Screen, x, y, main, count, selected int) {
	e, p := &t.explorer, t.styles.Semantic()
	title := t.GetTitle()
	if e.board != nil {
		title = fmt.Sprintf("[%s::b]POD BOARD[-::-]  ", p.Focus) + title
	}
	titleWidth := main - 2
	var summary string
	if e.loadFailed {
		summary = "LOAD FAILED"
	} else if t.toast {
		summary = "FAULTS ONLY"
	} else if e.hasChecks {
		summary = fmt.Sprintf("%d flagged", len(e.faults))
	}
	if e.loadFailed {
		titleWidth = max(1, main-len(summary)-5)
	}
	if marks := t.MarkSummary(); marks != "" {
		if len(marks)+len(summary)+14 > main {
			summary = ""
		}
		summary = strings.TrimSpace(marks + "   " + summary)
		titleWidth = max(1, main-len(summary)-5)
	}
	tview.Print(sc, title, x+1, y, titleWidth, tview.AlignLeft, p.Text.Color())
	used := min(titleWidth, tview.TaggedStringWidth(title)) + 3
	if summary != "" && main-used >= len(summary)+2 {
		color := p.Muted
		if e.loadFailed {
			color = p.Failure
		} else if len(e.faults) > 0 || t.toast {
			color = p.Warning
		}
		tview.Print(sc, "[::b]"+summary, x+used, y, main-used-2, tview.AlignRight, color.Color())
		room := main - used - len(summary) - 5
		if e.hasChecks && !e.loadFailed && !t.toast && count > 1 && room >= 8 {
			width := min(26, room, count)
			t.drawFaultMap(sc, x+main-len(summary)-4-width, y, width, count, selected)
		}
	}
}

// drawFaultMap projects the sorted result onto a small strip. One flagged
// row is enough to light a bin, even when there are thousands of matches.
// Each bin is a binary search, so a redraw never walks the full table.
func (t *Table) drawFaultMap(sc tcell.Screen, x, y, width, count, selected int) {
	p := t.styles.Semantic()
	rows := t.explorer.faults
	for col := range width {
		first, last := col*count/width+1, (col+1)*count/width
		idx := sort.SearchInts(rows, first)
		flagged := idx < len(rows) && rows[idx] <= last
		char, color := '─', p.Muted
		if t.noIcon {
			char = '-'
		}
		if flagged {
			char, color = '┃', p.Warning
			if t.noIcon {
				char = '!'
			}
		}
		style := tcell.StyleDefault.Foreground(color.Color()).Background(p.Canvas.Color())
		if selected >= first && selected <= last {
			style = style.Reverse(true).Bold(true)
		}
		sc.SetContent(x+col, y, char, nil, style)
	}
}

func washLine(sc tcell.Screen, x, y, w int, bg tcell.Color) {
	for end := x + w; x < end; {
		r, c, style, size := sc.GetContent(x, y)
		sc.SetContent(x, y, r, c, style.Background(bg))
		x += max(1, size)
	}
}

func explorerText(text string) string {
	return strings.Join(strings.Fields(logstream.SafeText(text)), " ")
}

// Keep the generated suffix visible so replicas with a common prefix can
// still be distinguished. Short fields and raw model values are unchanged.
func fitResourceName(text string, width int) string {
	// Printable ASCII occupies one cell per byte. Avoid two grapheme walks
	// for long generated names, but keep the same locale-dependent ellipsis.
	if width >= 12 && len(text) > width && printableName(text) {
		const ellipsis = string(tview.SemigraphicsHorizontalEllipsis)
		tail := min(8, width/3)
		return text[:width-tail-runewidth.StringWidth(ellipsis)] + ellipsis + text[len(text)-tail:]
	}
	if width < 12 || runewidth.StringWidth(text) <= width {
		return Truncate(text, width)
	}
	tail := runewidth.TruncatePrefix(text, min(8, width/3), "")
	return Truncate(text, width-runewidth.StringWidth(tail)) + tail
}

func printableName(text string) bool {
	for i := range len(text) {
		if text[i] < ' ' || text[i] > '~' {
			return false
		}
	}
	return true
}

func (t *Table) drawInspector(sc tcell.Screen, x, y, w, h int) {
	p := t.styles.Semantic()
	bg := p.Panel.Color()
	for row := range h {
		washLine(sc, x, y+row, w, bg)
	}
	x, w = x+2, w-4
	line := 0
	write := func(at, dx, width int, color config.Color, bold bool, text string) {
		if at >= h || dx >= w || width <= 0 {
			return
		}
		text = tview.Escape(Truncate(text, width))
		if bold {
			text = "[::b]" + text
		}
		tview.Print(sc, text, x+dx, y+at, width, tview.AlignLeft, config.ReadableForeground(color.Color(), bg))
	}
	heading := func(label string) {
		write(line, 0, w, p.Focus, true, label)
		line++
	}
	heading("INSPECTOR")
	id, ok := t.GetRowID(t.GetSelectedRowIndex())
	if !ok || id == "" || t.renderedFilter == nil {
		write(line+1, 0, w, p.Muted, false, "Select a row to see details")
		return
	}
	event, ok := t.renderedFilter.FindRow(id)
	if !ok {
		return
	}
	header := t.renderedFilter.Header()
	value := t.inspectorFields(header, event.Row.Fields)
	identity := inspectorIdentity(id, value)
	for _, part := range inspectorLines(identity, w) {
		if line >= min(5, h-3) {
			write(line, 0, w, p.Text, true, fitResourceName(identity, w))
			line++
			break
		}
		write(line, 0, w, p.Text, true, part)
		line++
	}
	if h >= 14 {
		line++
	}
	line = t.drawInspectorValues(write, value, line, w, h)
	if h < 14 {
		return
	}
	line++
	if check := value("VALID"); check != "" && line+2 < h {
		write(line, 0, w, p.Warning, true, "FLAGGED")
		line++
		for _, part := range tview.WordWrap(tview.Escape(check), w) {
			if line >= h-1 {
				return
			}
			tview.Print(sc, part, x, y+line, w, tview.AlignLeft, config.ReadableForeground(p.Text.Color(), bg))
			line++
		}
		line++
	}
	if line+2 >= h {
		return
	}
	heading("INVESTIGATE")
	write(line, 0, w, p.Text, false, t.investigationTip(value(explorerStatus), value("VALID") != ""))
	line++
	for _, key := range []tcell.Key{KeyD, KeyL, KeyY} {
		if action, ok := t.actions.Get(key); ok && action.Opts.Visible && !action.Opts.Dangerous {
			write(line, 0, w, p.Text, false, fmt.Sprintf("%-4s%s", tcell.KeyNames[key], action.Description))
			line++
		}
	}
	t.drawPodChanges(write, line+1, w, h)
}

func (t *Table) investigationTip(status string, flagged bool) string {
	switch t.gvr.String() {
	case client.HmGVR.String():
		return "r   Release history"
	case client.HmhGVR.String():
		return "Enter   Revision values"
	case client.FluxGVR.String():
		return "g   Related resources"
	case client.DpGVR.String(), client.StsGVR.String(), client.DsGVR.String():
		return ":rollout   Replica progress"
	case client.CjGVR.String(), client.JobGVR.String():
		return ":job-review   Run history"
	case client.SvcGVR.String():
		return ":network-review   Service path"
	case client.NodeGVR.String():
		return ":maintenance   Disruption risk"
	case client.NsGVR.String():
		return ":capacity   Requests and usage"
	case client.RoGVR.String(), client.RobGVR.String(), client.CrGVR.String(), client.CrbGVR.String():
		return ":access   Check permissions"
	case client.IngGVR.String():
		return ":tls   Certificate details"
	case client.PvGVR.String(), client.PvcGVR.String():
		return ":storage   Volume diagnosis"
	case client.PodGVR.String():
		switch status {
		case "Running":
			if flagged {
				return "Check readiness probes and gates"
			}
		case "CrashLoopBackOff", "Error":
			return ":troubleshoot   Last termination"
		case "OOMKilled":
			return ":pressure   Memory limits"
		case "Pending", "ContainerCreating":
			return ":troubleshoot   Scheduling events"
		case "ImagePullBackOff", "ErrImagePull":
			return ":troubleshoot   Image pull events"
		}
	}
	return ":troubleshoot   Snapshot"
}

func (t *Table) inspectorFields(header model1.Header, fields model1.Fields) func(string) string {
	// Only include known display fields. Do not dump arbitrary columns, labels,
	// annotations, raw objects, error bodies or hidden values in this pane.
	return func(field string) string {
		i, found := header.IndexOf(field, true)
		if !found || i >= len(fields) || header[i].Hide || (header[i].MX && !t.hasMetrics) {
			return ""
		}
		return explorerText(fields[i])
	}
}

// Wrap at the namespace boundary first. Keep the generated suffix with
// the Pod name instead of leaving the last one or two characters alone.
func inspectorLines(identity string, width int) []string {
	if ns, name, ok := strings.Cut(identity, "/"); ok && runewidth.StringWidth(identity) > width {
		return strings.Split(runewidth.Wrap(ns+"/", width)+"\n"+runewidth.Wrap(name, width), "\n")
	}
	return strings.Split(runewidth.Wrap(identity, width), "\n")
}

func inspectorIdentity(id string, value func(string) string) string {
	identity := explorerText(id)
	if name := value("NAME"); name != "" {
		identity = name
		if ns := value("NAMESPACE"); ns != "" && ns != "-" {
			identity = ns + "/" + name
		}
	}

	return identity
}

type inspectorWriter func(row, x, width int, color config.Color, bold bool, text string)

func (t *Table) drawInspectorValues(write inspectorWriter, value func(string) string, line, w, h int) int {
	p := t.styles.Semantic()
	fault := value("VALID") != ""
	fields := []string{
		explorerStatus, tableReadyColumn, tableRestartsColumn, "AGE", "STATE", "PHASE", "HEALTH",
		"AVAILABLE", "DESIRED", "CURRENT", "UP-TO-DATE", "KIND", "TYPE", "CLUSTER-IP", "IP", tableNodeColumn,
		"QOS", tableCPUColumn, tableMemColumn, "SERVICE-ACCOUNT", "VERSION", "REVISION", "EXPIRES", "SOURCE",
	}
	switch t.gvr.String() {
	case client.HmGVR.String(), client.HmhGVR.String():
		fields = []string{explorerStatus, "REVISION", "CHART", "APP VERSION", "AGE"}
	case client.FluxGVR.String():
		fields = []string{explorerStatus, "KIND", "SUSPEND", "REVISION", "SOURCE", "AGE"}
	}
	for _, field := range fields {
		v := value(field)
		if v == "" {
			continue
		}
		color := p.Text
		if statusColumn(field) {
			c := t.statusColor(field, v, tcell.ColorDefault)
			if c.Hex() >= 0 {
				color = config.Color(fmt.Sprintf("#%06x", c.Hex()))
			}
		}
		if field == explorerStatus && fault && v == "Running" {
			color = p.Warning
		}
		if t.isPodTable() {
			v = podInspectorValue(field, v)
		}
		label := strings.ToLower(field)
		if field == "SERVICE-ACCOUNT" {
			label = "account"
		}
		labelWidth := min(13, w-22)
		write(line, 0, labelWidth-1, p.Muted, false, label)
		write(line, labelWidth, w-labelWidth, color, field == explorerStatus, v)
		line++
		if line >= h-1 {
			break
		}
	}

	return line
}

func podInspectorValue(field, v string) string {
	switch field {
	case tableCPUColumn, tableMemColumn:
		if _, err := strconv.ParseUint(v, 10, 64); err == nil {
			if field == tableCPUColumn {
				return v + "m"
			}
			return v + "Mi"
		}
	case "QOS":
		switch v {
		case "GA":
			return "Guaranteed"
		case "BU":
			return "Burstable"
		case "BE":
			return "BestEffort"
		}
	}
	return v
}
