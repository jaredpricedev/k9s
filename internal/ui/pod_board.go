// SPDX-License-Identifier: Apache-2.0
// Modified for k9+; see NOTICE.

package ui

import (
	"fmt"
	"sort"
	"strconv"
	"strings"
	"time"

	"github.com/derailed/k9s/internal/client"
	"github.com/derailed/k9s/internal/model1"
	"github.com/derailed/k9s/internal/render"
)

// The board is a projection of exactly the sorted rows under the cursor.
// It never subscribes to the API or retains an object, a label or log content.
type podBoard struct {
	nodes             []*podLane
	current           map[string]podState
	stats             podTotals
	profiles          [3]podProfile
	changes           []podChange
	scope             boardScope
	height            int
	overview          bool
	health, placement bool
	hits              []podHit
}
type boardScope struct {
	namespace, filter, selector string
	faultsOnly                  bool
}
type podState struct {
	status, ready, restarts string
}
type podChange struct {
	at, id, text string
	flagged      bool
}
type podLane struct {
	name          string
	faults, other []int
	rows          []int
	podTotals
}
type podTotals struct {
	total, ready, flagged, restarted, restarts, restartSamples int
	cpu, memory                                                podMeasure
}
type podMeasure struct {
	sum int64
	n   int
}

func (t *Table) TogglePodBoard() {
	if !t.explorer.enabled || !t.isPodTable() {
		return
	}
	if t.explorer.board != nil {
		t.explorer.board = nil
		return
	}
	t.explorer.board = &podBoard{}
	t.observePods()
}

func (t *Table) ResetPodBoard() {
	if t.explorer.board != nil {
		t.explorer.board = &podBoard{}
	}
}

func (t *Table) NextNodeAvailability() string {
	if t.explorer.board == nil {
		return "Open the Pod board with F6"
	}
	if !t.explorer.board.placement || len(t.explorer.board.nodes) == 0 {
		return "No node data in this view"
	}
	if len(t.explorer.board.nodes) < 2 {
		return "Only one placement group in this view"
	}
	return ""
}

func (b *podBoard) laneFor(row int) int {
	for i, lane := range b.nodes {
		idx := sort.SearchInts(lane.rows, row)
		if idx < len(lane.rows) && lane.rows[idx] == row {
			return i
		}
	}
	return -1
}

// NextPodNode visits each represented node and the unscheduled group. A
// flagged Pod is preferred, falling back to the first row in table order.
func (t *Table) NextPodNode() {
	if t.NextNodeAvailability() != "" {
		return
	}
	b := t.explorer.board
	lane := b.nodes[(b.laneFor(t.GetSelectedRowIndex())+1)%len(b.nodes)]
	t.Select(lane.target(), 0)
}

func (lane *podLane) target() int {
	if len(lane.faults) > 0 {
		return lane.faults[0]
	}
	return lane.rows[0]
}

func (m *podMeasure) add(v string) {
	if n, err := strconv.ParseInt(v, 10, 40); err == nil && n >= 0 {
		m.sum += n
		m.n++
	}
}
func (s *podTotals) add(state podState, flagged bool, cpu, mem string) {
	s.total++
	if flagged {
		s.flagged++
	} else if state.status == render.PhaseRunning {
		a, b, ok := strings.Cut(state.ready, "/")
		if ok && a == b && a != "0" && a != "" {
			s.ready++
		}
	}
	if n, err := strconv.Atoi(state.restarts); err == nil && n >= 0 {
		s.restarts += n
		s.restartSamples++
		if n > 0 {
			s.restarted++
		}
	}
	s.cpu.add(cpu)
	s.memory.add(mem)
}

// Resolve columns once per refresh. Absent, hidden and unavailable metrics
// must stay unknown. Sum only reported per-Pod values, in table units.
func (t *Table) boardColumn(name string) int {
	header := t.renderedFilter.Header()
	i, found := header.IndexOf(name, true)
	if !found || header[i].Hide || header[i].MX && !t.hasMetrics {
		return -1
	}
	return i
}
func boardField(fields model1.Fields, i int) string {
	if i < 0 || i >= len(fields) {
		return ""
	}
	return fields[i]
}

func (t *Table) observePods() {
	b := t.explorer.board
	data := t.renderedFilter
	if b == nil || data == nil {
		return
	}
	scope := boardScope{namespace: data.GetNamespace(), filter: t.CommittedFilter(), faultsOnly: t.toast}
	if selector := t.GetModel().GetLabelSelector(); selector != nil {
		scope.selector = selector.String()
	}
	if b.scope != scope {
		b.current, b.changes = nil, nil
		b.scope = scope
	}
	status, ready, restarts := t.boardColumn(explorerStatus), t.boardColumn(tableReadyColumn), t.boardColumn(tableRestartsColumn)
	node, cpu, mem := t.boardColumn(tableNodeColumn), t.boardColumn(tableCPUColumn), t.boardColumn(tableMemColumn)
	b.hits = b.hits[:0]
	b.health = t.explorer.hasChecks && status >= 0 && ready >= 0
	b.placement = node >= 0
	byNode := make(map[string]*podLane)
	b.nodes = nil
	b.stats = podTotals{}
	b.profiles = [3]podProfile{}
	next := make(map[string]podState, data.RowCount())
	now := time.Now().Format("15:04:05")
	total := data.RowCount()
	fault := 0
	data.RowsRange(func(i int, event model1.RowEvent) bool {
		fields, id := event.Row.Fields, event.Row.ID
		name := boardField(fields, node)
		if name == "" || name == render.NAValue || name == "<none>" || name == "-" {
			name = ""
		}
		lane := byNode[name]
		if lane == nil {
			lane = &podLane{name: name}
			byNode[name] = lane
			b.nodes = append(b.nodes, lane)
		}
		row := i + 1
		lane.rows = append(lane.rows, row)
		flagged := fault < len(t.explorer.faults) && t.explorer.faults[fault] == row
		if flagged {
			fault++
			lane.faults = append(lane.faults, row)
		}
		state := podState{boardField(fields, status), boardField(fields, ready), boardField(fields, restarts)}
		c, m := boardField(fields, cpu), boardField(fields, mem)
		before := lane.ready
		lane.add(state, flagged, c, m)
		if !flagged && before == lane.ready {
			lane.other = append(lane.other, row)
		}
		b.stats.add(state, flagged, c, m)
		for j, sample := range [3]string{state.restarts, c, m} {
			b.profiles[j].observe(i, total, sample)
		}
		if b.current != nil {
			before, seen := b.current[id]
			if change := podTransition(before, state, seen); change != "" {
				b.record(now, id, change, flagged)
			}
		}
		next[id] = state
		return true
	})
	for id := range b.current {
		if _, ok := next[id]; !ok {
			b.record(now, id, "Left results", false)
		}
	}
	if b.current == nil && len(next) == 0 {
		return
	}
	b.current = next
	sort.Slice(b.nodes, func(i, j int) bool {
		a, z := b.nodes[i].name, b.nodes[j].name
		return a != "" && (z == "" || a < z)
	})
}

func podTransition(before, after podState, seen bool) string {
	switch {
	case !seen:
		return "Joined results · " + after.status
	case before.status != after.status:
		return before.status + " → " + after.status
	case before.ready != after.ready:
		return "Ready  " + before.ready + " → " + after.ready
	case before.restarts != after.restarts:
		return "Restarts  " + before.restarts + " → " + after.restarts
	}
	return ""
}

func (b *podBoard) record(at, id, msg string, flagged bool) {
	if !client.IsAllNamespaces(b.scope.namespace) {
		id = strings.TrimPrefix(id, b.scope.namespace+"/")
	}
	if len(b.changes) == 5 {
		b.changes = b.changes[:4]
	}
	b.changes = append(b.changes, podChange{})
	copy(b.changes[1:], b.changes)
	b.changes[0] = podChange{at, explorerText(id), explorerText(msg), flagged}
}

func (m podMeasure) value(unit string) string {
	if m.n == 0 {
		return "n/a"
	}
	return fmt.Sprintf("%d%s", m.sum, unit)
}
