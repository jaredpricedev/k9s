// SPDX-License-Identifier: Apache-2.0
// Modified for k9+; see NOTICE.

package view

import (
	"cmp"
	"slices"
	"strconv"
	"strings"

	"github.com/derailed/k9s/internal/hubble"
	"github.com/derailed/k9s/internal/ui"
	"github.com/derailed/tcell/v2"
	"github.com/derailed/tview"
	"github.com/mattn/go-runewidth"
)

const (
	hubbleMapMode = "flow map"
	hubbleDropped = "DROPPED"
	hubbleError   = "ERROR"
	flowArrow     = "->"
)

// Map rows are directed observations, not inferred connections or services.
// Never merge anonymous endpoints just because names or kinds coincide.
type hubbleLinkKey struct {
	from, to, protocol string
	port               uint32
	anonymousID        uint64
}

func observedLink(e *hubble.Event) hubbleLinkKey {
	key := hubbleLinkKey{from: e.Source.Key(), to: e.Destination.Key(), protocol: e.Protocol, port: e.DestinationPort}
	if e.Source.Pod == "" && e.Source.IP == "" || e.Destination.Pod == "" && e.Destination.IP == "" {
		key.anonymousID = e.ID
	}
	return key
}

type hubbleCounts struct {
	Count, drops, errors int
}

func (c *hubbleCounts) add(verdict string) {
	c.Count++
	switch verdict {
	case hubbleDropped:
		c.drops++
	case hubbleError:
		c.errors++
	}
}

type hubbleLink struct {
	key hubbleLinkKey
	hubbleCounts
	sample int // index into the current displayed slice
}

func (w *HubbleView) mapAvailability() string {
	if w.mode == hubblePeersMode || w.mode == hubbleMapMode {
		return ""
	}
	return "Open the peer list to switch maps"
}

func (w *HubbleView) toggleMap() {
	if w.mapAvailability() != "" {
		return
	}
	w.freeze()
	if w.mode == hubbleMapMode {
		w.mode = hubblePeersMode
		w.table.Select(w.peerRow, 0)
	} else {
		w.peerRow, _ = w.table.GetSelection()
		w.mode = hubbleMapMode
		w.table.Select(1, 0)
	}
	w.table.SetOffset(0, 0)
	w.render()
}

func (w *HubbleView) matchesConversation(e *hubble.Event) bool {
	if w.drill != nil {
		return observedLink(e) == *w.drill
	}
	return e.Source.Key() == w.peer.Key() || e.Destination.Key() == w.peer.Key()
}

func (w *HubbleView) collectLinks() int {
	peak := 0
	index := make(map[hubbleLinkKey]int)
	clear(w.links)
	w.links = w.links[:0]
	for i := range w.displayed {
		event := &w.displayed[i]
		if !w.query.Match(event) {
			continue
		}
		key := observedLink(event)
		row, ok := index[key]
		if !ok {
			row = len(w.links)
			index[key] = row
			w.links = append(w.links, hubbleLink{key: key, sample: i})
		}
		w.links[row].add(event.Verdict)
		peak = max(peak, w.links[row].Count)
	}
	// Keep the highest counts of observed drops and errors nearest the top.
	// Capture order breaks ties, independent of map iteration.
	slices.SortStableFunc(w.links, func(a, b hubbleLink) int {
		return cmp.Or(cmp.Compare(b.drops+b.errors, a.drops+a.errors), cmp.Compare(b.Count, a.Count))
	})
	return peak
}

func mapEndpoint(p *hubble.Peer, width int) string {
	name := p.Pod
	if name == "" {
		name = p.IP
	}
	if name == "" {
		name = hubbleUnknown
	}
	if p.Cluster != "" {
		name = p.Cluster + "/" + name
	}
	name = hubble.Clean(name)
	if width >= 10 && runewidth.StringWidth(name) > width {
		tail := runewidth.TruncatePrefix(name, min(8, width/2), "")
		return ui.Truncate(name, width-runewidth.StringWidth(tail)) + tail
	}
	return ui.Truncate(name, width)
}

func (w *HubbleView) renderFlowMap(width, row int, keep bool) int {
	var selected hubbleLinkKey
	if keep && row > 0 && row <= len(w.links) {
		selected = w.links[row-1].key
	}
	if w.drill != nil {
		selected = *w.drill
		keep = true
		w.drill = nil
	}
	peak := w.collectLinks()
	wide := width >= 96
	compact := width < 64
	ports := width >= 46
	headers := []string{"SOURCE", flowArrow, "DESTINATION"}
	eventHeader := "EVENTS"
	if compact {
		headers, eventHeader = []string{"FROM", flowArrow, "TO"}, "N"
	}
	if ports {
		headers = append(headers, "PROTO/DST")
	}
	headers = append(headers, eventHeader, "DROP", "ERR")
	if wide {
		headers = append(headers, "VOLUME")
	}
	w.putRow(0, headers...)
	budget := max(4, (width-40)/2)
	if wide {
		budget -= 6
	}
	if compact {
		budget = max(4, (width-25)/2)
		if ports {
			budget = max(4, (width-34)/2)
		}
	}
	for i := range w.links {
		link := &w.links[i]
		e := &w.displayed[link.sample]
		if keep && link.key == selected {
			row = i + 1
		}
		values := []string{mapEndpoint(&e.Source, budget), flowArrow, mapEndpoint(&e.Destination, budget)}
		if ports {
			protocol := e.Protocol
			if e.DestinationPort != 0 {
				protocol += "/" + strconv.FormatUint(uint64(e.DestinationPort), 10)
			}
			values = append(values, protocol)
		}
		w.putCounts(i+1, &link.hubbleCounts, values...)
		w.table.GetCell(i+1, 1).SetTextColor(w.rowColors.category)
		if wide {
			// Relative to the most frequent visible group. Never a rate or percent.
			bar := strings.Repeat("#", (10*link.Count+peak-1)/peak)
			w.table.SetCell(i+1, 7, tview.NewTableCell(bar).SetTextColor(w.rowColors.category).SetBackgroundColor(w.rowColors.canvas))
		}
	}
	return row
}

func (w *HubbleView) putCounts(row int, counts *hubbleCounts, values ...string) {
	col := len(values)
	values = append(values, strconv.Itoa(counts.Count), strconv.Itoa(counts.drops), strconv.Itoa(counts.errors))
	w.putRow(row, values...)
	for i, value := range []int{counts.Count, counts.drops, counts.errors} {
		cell := w.table.GetCell(row, col+i)
		if i > 0 && value > 0 {
			cell.SetTextColor(w.rowColors.failure).SetAttributes(tcell.AttrBold)
		}
	}
}

func (w *HubbleView) flagAt(idx int) bool {
	switch w.mode {
	case hubblePeersMode:
		p := &w.peers[idx]
		return p.drops+p.errors > 0
	case hubbleMapMode:
		l := &w.links[idx]
		return l.drops+l.errors > 0
	case hubbleConversationMode:
		return w.rows[idx].Verdict == hubbleDropped || w.rows[idx].Verdict == hubbleError
	}
	return false
}

func (w *HubbleView) nextFlag(reverse bool) (index int, reason string) {
	var n int
	switch w.mode {
	case hubblePeersMode:
		n = len(w.peers)
	case hubbleMapMode:
		n = len(w.links)
	case hubbleConversationMode:
		n = len(w.rows)
	default:
		return 0, "Open peers, the flow map or a conversation first"
	}
	row, _ := w.table.GetSelection()
	row = max(1, row)
	direction := 1
	if reverse {
		direction = -1
	}
	for step := 1; step <= n; step++ {
		idx := (row - 1 + direction*step + n) % n
		if w.flagAt(idx) {
			return idx + 1, ""
		}
	}
	return 0, "No dropped or error verdicts in these results"
}

func (w *HubbleView) mapKey(e *tcell.EventKey) bool {
	switch {
	case e.Rune() == 'm':
		w.toggleMap()
	case e.Key() == tcell.KeyF3 || e.Key() == tcell.KeyF5:
		row, reason := w.nextFlag(e.Key() == tcell.KeyF5)
		if reason != "" {
			if w.app != nil {
				w.app.Flash().Info(reason)
			}
			return true
		}
		w.freeze()
		w.table.Select(row, 0)
		w.render()
	default:
		return false
	}
	return true
}

// These hints describe only the retained events. Keep coverage, eviction,
// diagnostics and the current filter accessible in the full status page.
func (w *HubbleView) flowHints(width int) string {
	freeze := "s freeze"
	if w.frozen {
		freeze = "s resume"
	}
	var hint string
	switch w.mode {
	case hubbleMapMode:
		hint = "m peers"
	case hubblePeersMode:
		hint = "m flow map"
	case hubbleConversationMode:
		hint = "Enter detail"
	default:
		return ""
	}
	if width < 44 {
		return hint + "  F3/F5  " + freeze
	}
	items := []string{hint, "F3/F5 drop/error", freeze}
	if width >= 57 {
		items = append(items, "S status")
	}
	if width >= 70 {
		items = append(items, "Esc back")
	}
	if width >= 100 && w.mode != hubbleConversationMode {
		items = append(items, "Enter events")
	}
	return strings.Join(items, " | ")
}
