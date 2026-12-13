// SPDX-License-Identifier: Apache-2.0
// Native Cilium/Hubble integration for k9+.
// Modified for k9+; see NOTICE.
package view

import (
	"context"
	"fmt"
	"slices"
	"sort"
	"strings"
	"sync/atomic"
	"time"

	"github.com/derailed/k9s/internal/client"
	"github.com/derailed/k9s/internal/config"
	"github.com/derailed/k9s/internal/hubble"
	"github.com/derailed/k9s/internal/model"
	"github.com/derailed/k9s/internal/ui"
	"github.com/derailed/k9s/internal/view/cmd"
	"github.com/derailed/tcell/v2"
	"github.com/derailed/tview"
	"k8s.io/apimachinery/pkg/labels"
)

const (
	hubbleStatusMode       = "status"
	hubblePeersMode        = "peers"
	hubbleConversationMode = "conversation"
	hubbleHelpMode         = "help"
	hubbleStatusDetailMode = "status-detail"
	hubbleUnknown          = "unknown"
	hubbleForwarded        = "FORWARDED"
)

type hubblePeerRow struct {
	Peer hubble.Peer
	hubbleCounts
}

type hubbleTableState struct {
	mode, expression, peer string
	revision, style        uint64
	width                  int
}

// All view fields belong to the draw goroutine. Only Session ingests concurrently.
type HubbleView struct {
	statusOnly               bool
	started                  bool
	helpReturn               string
	statusReturn, statusFull string
	*tview.Flex
	app                      *App
	table                    *hubbleTable
	detail, status           *tview.TextView
	prompt                   *tview.InputField
	pages                    *tview.Pages
	scope                    hubble.Scope
	resolve                  func(context.Context) (hubble.Scope, error)
	config                   hubble.Config
	session                  *hubble.Session
	query                    hubble.Query
	mode, expression, notice string
	frozen                   bool
	displayed                []hubble.Event
	rows                     []hubble.Event
	peers                    []hubblePeerRow
	peer                     hubble.Peer
	links                    []hubbleLink
	drill                    *hubbleLinkKey
	linkRow                  int
	selected                 hubble.Event
	cancel                   context.CancelFunc
	generation               uint64
	originalCapture          func(*tcell.EventKey) *tcell.EventKey
	prompting                bool
	peerRow, flowRow         int
	displayedRevision        uint64
	renderedTable            bool
	tableState               hubbleTableState
	nodeRows                 []hubble.Node
	nodeVersion, nodeError   string
	styleGeneration          uint64
	contextName              string
	palette                  config.SemanticPalette
	rowColors                hubbleRowColors
}

var _ model.Component = (*HubbleView)(nil)

func newHubbleView(scope hubble.Scope, statusOnly bool) *HubbleView {
	w := &HubbleView{
		statusOnly: statusOnly, Flex: tview.NewFlex().SetDirection(tview.FlexRow), scope: scope, mode: hubblePeersMode,
		table: &hubbleTable{Table: tview.NewTable()}, detail: tview.NewTextView(), status: tview.NewTextView(), prompt: tview.NewInputField(), pages: tview.NewPages(),
	}
	w.table.palette = w.semanticPalette
	w.StylesChanged(nil)
	if statusOnly {
		w.mode = hubbleStatusMode
	}
	w.table.SetSelectable(true, false).SetFixed(1, 0)
	w.detail.SetDynamicColors(true).SetWrap(true).SetScrollable(true)
	w.status.SetDynamicColors(true).SetWrap(false)
	w.prompt.SetLabel("Filter: ")
	w.pages.AddPage("table", w.table, true, true).AddPage(modeDetail, w.detail, true, false)
	w.AddItem(w.status, 5, 0, false).AddItem(w.pages, 0, 1, true)
	w.SetBorder(true)
	w.table.SetInputCapture(w.key)
	w.detail.SetInputCapture(w.key)
	w.table.SetMouseCapture(func(action tview.MouseAction, event *tcell.EventMouse) (tview.MouseAction, *tcell.EventMouse) {
		w.freeze()
		return action, event
	})
	w.prompt.SetDoneFunc(func(key tcell.Key) {
		if key == tcell.KeyEnter {
			w.applyFilter(w.prompt.GetText())
		}
		if key == tcell.KeyEnter || key == tcell.KeyEscape {
			w.prompting = false
			w.RemoveItem(w.prompt)
			w.focusContent()
		}
	})
	return w
}
func (*HubbleView) Name() string                           { return "Cilium / Hubble" }
func (*HubbleView) SetCommand(*cmd.Interpreter)            {}
func (*HubbleView) SetLabelSelector(labels.Selector, bool) {}
func (w *HubbleView) SetFilter(s string, _ bool)           { w.applyFilter(s) }
func (w *HubbleView) InCmdMode() bool                      { return w.prompting }
func (*HubbleView) ExtraHints() map[string]string          { return nil }
func (w *HubbleView) Hints() model.MenuHints               { return w.Actions().Hints() }
func (w *HubbleView) Init(ctx context.Context) error {
	var err error
	w.app, err = extractApp(ctx)
	if err != nil {
		return err
	}
	ct, err := w.app.Config.CurrentContext()
	if err != nil {
		return err
	}
	w.config = ct.Hubble
	w.contextName = w.app.Config.ActiveContextName()
	w.StylesChanged(w.app.Styles)
	w.SetTitle(" Cilium / Hubble " + w.app.Config.ActiveContextName() + " ")
	return nil
}
func (w *HubbleView) Start() {
	if w.started {
		return
	}
	w.started = true
	w.app.Styles.RemoveListener(w)
	w.app.Styles.AddListener(w)
	w.StylesChanged(w.app.Styles)
	w.originalCapture = w.app.GetInputCapture()
	w.app.SetInputCapture(func(e *tcell.EventKey) *tcell.EventKey {
		if w.prompting {
			return e
		}
		if !w.app.Prompt().InCmdMode() && (e.Rune() == '/' || e.Rune() == '?' || e.Key() == tcell.KeyEscape) {
			return w.key(e)
		}
		if w.originalCapture != nil {
			return w.originalCapture(e)
		}
		return e
	})
	// Back from a pod jump preserves the inspected snapshot. Resume is explicit.
	if w.session != nil {
		w.frozen = true
		w.notice = "Observation stopped while away; r reconnects (possible gap)"
		w.render()
		return
	}
	w.restart()
}
func (w *HubbleView) Stop() {
	wasStarted := w.started
	w.started = false
	w.generation++
	if w.cancel != nil {
		w.cancel()
		w.cancel = nil
	}
	w.freeze()
	if w.app != nil && wasStarted {
		w.app.Styles.RemoveListener(w)
		w.app.SetInputCapture(w.originalCapture)
	}
}
func (w *HubbleView) restart() {
	if w.app == nil {
		return
	}
	if w.contextName != w.app.Config.ActiveContextName() {
		w.notice = "Context changed; reopen Hubble for this context"
		w.render()
		return
	}
	if w.cancel != nil {
		w.cancel()
	}
	w.generation++
	generation := w.generation
	ctx, cancel := context.WithCancel(context.Background())
	w.cancel = cancel
	w.notice = "History/live handoff and reconnect may have gaps"
	// Resolution and connection never run on the draw goroutine.
	resolve := w.resolve
	scope := w.scope
	cfg := w.config
	q := w.query
	go func() {
		var err error
		if resolve != nil {
			scope, err = resolve(ctx)
		}
		if ctx.Err() != nil {
			return
		}
		w.app.QueueUpdateDraw(func() {
			if ctx.Err() != nil || generation != w.generation || !w.started || w.contextName != w.app.Config.ActiveContextName() {
				return
			}
			if err != nil {
				w.notice = err.Error()
				w.render()
				return
			}
			scope.Cluster = cfg.ClusterName
			w.scope = scope
			w.session = hubble.NewSession(cfg, scope, q, 10000)
			w.displayed = nil
			w.displayedRevision = 0
			w.renderedTable = false
			w.frozen = false
			w.peer = hubble.Peer{}
			w.links, w.drill = nil, nil
			w.rows = nil
			if w.statusOnly {
				w.mode = hubbleStatusMode
			} else {
				w.mode = hubblePeersMode
			}
			session := w.session
			w.render()
			go session.Run(ctx)
			go w.refreshLoop(ctx, generation)
		})
	}()
}
func (w *HubbleView) refreshLoop(ctx context.Context, generation uint64) {
	timer := time.NewTicker(250 * time.Millisecond)
	defer timer.Stop()
	var queued atomic.Bool
	for {
		select {
		case <-ctx.Done():
			return
		case <-timer.C:
			if !queued.CompareAndSwap(false, true) {
				continue
			}
			w.app.QueueUpdateDraw(func() {
				defer queued.Store(false)
				if generation == w.generation && w.started && w.contextName == w.app.Config.ActiveContextName() {
					w.render()
				}
			})
		}
	}
}
func (w *HubbleView) focus(p tview.Primitive) {
	if w.app != nil {
		w.app.SetFocus(p)
	}
}
func (w *HubbleView) freeze() {
	if w.statusOnly {
		return
	}
	if w.frozen {
		return
	}
	w.frozen = true /* displayed is exactly the dataset last painted, never a newer snapshot. */
}
func (w *HubbleView) applyFilter(s string) {
	q, err := hubble.Compile(s)
	if err != nil {
		w.notice = err.Error() + "; previous filter preserved"
		w.render()
		return
	}
	oldStructured := w.query.Text == "" && w.expression != ""
	w.expression = s
	w.query = q
	w.notice = ""
	if strings.ContainsAny(s, "=<>!") || oldStructured {
		w.restart()
	} else {
		w.render()
	}
}
func (w *HubbleView) key(e *tcell.EventKey) *tcell.EventKey {
	if w.prompting {
		return e
	}
	if w.mapKey(e) {
		return nil
	}
	if e.Key() == tcell.KeyEscape || e.Rune() == 'q' {
		return w.back(e)
	}
	if e.Key() == tcell.KeyEnter {
		return w.inspect()
	}
	switch e.Rune() {
	case 'S':
		if w.mode != hubbleStatusDetailMode {
			w.statusReturn = w.mode
		}
		w.mode = hubbleStatusDetailMode
		w.render()
		w.focus(w.detail)
		return nil
	case 's':
		if w.app != nil && w.cancel == nil {
			w.restart()
			return nil
		}
		if w.mode == hubbleStatusMode {
			return nil
		}
		if w.frozen {
			w.frozen = false
			if w.mode == modeDetail {
				w.mode = hubbleConversationMode
				w.focusContent()
			}
		} else {
			w.freeze()
		}
		w.render()
		return nil
	case 'r':
		w.restart()
		return nil
	case '/':
		w.freeze()
		w.prompting = true
		w.prompt.SetText(w.expression)
		w.AddItem(w.prompt, 1, 0, false)
		w.focus(w.prompt)
		return nil
	case '1', '2':
		w.freeze()
		var ev hubble.Event
		if w.mode == modeDetail {
			ev = w.selected
		} else if w.mode == hubbleConversationMode {
			row, _ := w.table.GetSelection()
			if row > 0 && row <= len(w.rows) {
				ev = w.rows[row-1]
			}
		}
		p := ev.Source
		if e.Rune() == '2' {
			p = ev.Destination
		}
		w.jump(&p)
		return nil
	case '?':
		if w.mode != hubbleHelpMode {
			w.helpReturn = w.mode
		}
		w.freeze()
		w.mode = hubbleHelpMode
		w.render()
		w.focus(w.detail)
		return nil
	}
	if hubbleNavigation(e) {
		w.freeze()
	}
	return e
}
func (w *HubbleView) jump(p *hubble.Peer) {
	if p.Pod == "" {
		w.notice = "No reported pod for this endpoint"
		w.render()
		return
	}
	// Relay can include remote clusters. A same-named local pod is not evidence
	// that the remote endpoint is the same object; refuse cross-cluster guesses.
	if p.Cluster != "" && p.Cluster != w.config.ClusterName {
		w.notice = "Pod cluster unverified: set hubble.clusterName to the local Cilium cluster name"
		w.render()
		return
	}
	if w.app != nil {
		pod := NewPod(client.PodGVR)
		pod.SetInstance(p.Pod)
		if err := w.app.inject(pod, false); err != nil {
			w.notice = err.Error()
			w.render()
		}
	}
}
func (w *HubbleView) render() {
	w.SetTitle(" Cilium / Hubble | " + w.mode + " | " + tview.Escape(hubble.Clean(w.scope.Title)) + " ")
	st := hubble.Status{Phase: "not connected"}
	var evicted uint64
	if w.session != nil {
		st = w.session.Status()
		stats := w.session.Store.Stats()
		evicted = stats.Evicted
		if !w.frozen && !w.statusOnly && stats.Revision != w.displayedRevision {
			if events, snapshotStats, changed := w.session.Store.SnapshotIfChanged(w.displayedRevision); changed {
				w.displayed = events
				w.displayedRevision = snapshotStats.Revision
				evicted = snapshotStats.Evicted
			}
		}
	}
	state := st.Phase
	if w.frozen {
		state = "FROZEN snapshot | collector: " + st.Phase
	}
	coverage := hubbleUnknown
	if st.CoverageKnown {
		coverage = fmt.Sprintf("%d connected / %d unavailable", st.Connected, st.Unavailable)
	}
	loss := fmt.Sprint(st.Lost)
	if st.Phase != "live observation" && st.Phase != "status only" {
		loss = "unknown (not observing)"
	}
	if w.statusOnly {
		loss = "not observed (status only)"
	}
	w.renderHubbleStatus(&st, state, coverage, loss, evicted)
	if w.mode == hubbleStatusDetailMode {
		switchStreamPage(w.pages, modeDetail)
		w.setDetail(w.statusFull + "\n\nCaptured scope: " + detailStyled(w.hubblePalette().foreground, "", w.scope.Title) +
			"\nReported coverage and loss describe this Relay observation. Missing events do not prove traffic was allowed or denied.\n" +
			"Esc returns to the prior view; r explicitly reconnects.")
		return
	}
	if w.mode == modeDetail {
		switchStreamPage(w.pages, modeDetail)
		w.setDetail(w.hubbleDetail(&w.selected))
		return
	}
	if w.mode == hubbleHelpMode {
		switchStreamPage(w.pages, modeDetail)
		w.setDetail(sharedActionHelp(w.Actions(), ui.ActionContext{}) + "\nHubble network inspection\n" +
			"\n" +
			":diagnostics hubble checks configured Relay readiness before observation.\n" +
			"m toggles the directed flow map and peers. F3/F5 jump to the next/previous drop or error.\n" +
			"Map groups use reported source, destination, protocol and destination port. Enter shows only that direction.\n" +
			"VOLUME compares event counts to the most frequent visible group. It does not measure bandwidth.\n" +
			"DROP and ERR count Relay verdicts. Groups are sorted by their sum. Zero does not establish reachability.\n" +
			"Peers count observed events in the retained dataset, not connections or requests.\n" +
			"Enter freezes peers, opens both directions, then event detail. Navigation also freezes.\n" +
			"s explicitly resumes. Incoming traffic cannot evict the frozen snapshot.\n" +
			"1 / 2 jump to reported source / destination pods. Esc backtracks.\n" +
			"r reconnects and replaces the dataset; history/live handoff can have gaps.\n" +
			"\n" +
			"/ plain text searches locally. Structured AND filters:\n" +
			"verdict=dropped protocol=tcp port=443 ip=10.0.0.0/8\n" +
			"Supported fields: verdict, protocol, port (either end), ip (either end).\n" +
			"Malformed expressions leave the prior filter intact. Valid structured changes restart observation.\n" +
			"\n" +
			"Missing flows do not prove traffic was allowed or denied. Coverage is Relay-reported.\n" +
			"No L7 record means visibility unknown. DNS success does not prove policy authorization.\n" +
			"L7 payloads are discarded; export, capture and policy changes are unavailable.")
		return
	}
	w.renderTable(&st)
}

//nolint:funlen // These layouts share selection and viewport preservation.
func (w *HubbleView) renderTable(st *hubble.Status) {
	switchStreamPage(w.pages, "table")
	_, _, width, _ := w.GetInnerRect()
	state := hubbleTableState{mode: w.mode, expression: w.expression, peer: w.peer.Key(), revision: w.displayedRevision, style: w.styleGeneration, width: width}
	narrow := width >= ui.MinTaskWidth-2 && width < 80
	nodesChanged := w.mode == hubbleStatusMode && (w.nodeVersion != st.Version || w.nodeError != st.CoverageError || !slices.Equal(w.nodeRows, st.Nodes))
	if w.renderedTable && state == w.tableState && !nodesChanged {
		return
	}
	keep := w.renderedTable && state.mode == w.tableState.mode
	w.renderedTable, w.tableState = true, state
	if w.mode == hubbleStatusMode {
		w.nodeRows = append(w.nodeRows[:0], st.Nodes...)
		w.nodeVersion, w.nodeError = st.Version, st.CoverageError
	}
	row, col := w.table.GetSelection()
	offR, offC := w.table.GetOffset()
	var selectedKey string
	if w.mode == hubblePeersMode && row > 0 && row <= len(w.peers) {
		selectedKey = w.peers[row-1].Peer.Key()
	}
	var selectedID uint64
	if keep && w.mode == hubbleConversationMode && row > 0 && row <= len(w.rows) {
		selectedID = w.rows[row-1].ID
	}
	w.table.Clear()
	put := w.putRow

	switch w.mode {
	case hubbleStatusMode:
		put(0, "NODE", "STATE", "VERSION")
		for i, n := range st.Nodes {
			put(i+1, n.Name, n.State, n.Version)
		}
		if len(st.Nodes) == 0 {
			put(1, "Node detail unavailable", st.CoverageError, st.Version)
		}
	case hubblePeersMode:
		put(0, "PEER", "KIND", "EVENTS", "DROP", "ERR")
		counts := map[string]hubblePeerRow{}
		for i := range w.displayed {
			e := &w.displayed[i]
			if !w.query.Match(e) {
				continue
			}
			p := w.scope.Other(e)
			v := counts[p.Key()]
			v.Peer = p
			v.add(e.Verdict)
			counts[p.Key()] = v
		}
		oldPeers := w.peers
		w.peers = w.peers[:0]
		for _, p := range counts {
			w.peers = append(w.peers, p)
		}
		if len(w.peers) < len(oldPeers) {
			clear(oldPeers[len(w.peers):])
		}
		sort.Slice(w.peers, func(i, j int) bool { return w.peers[i].Peer.Key() < w.peers[j].Peer.Key() })
		for i, p := range w.peers {
			w.putCounts(i+1, &p.hubbleCounts, ui.Truncate(p.Peer.String(), max(8, width-34)), p.Peer.Kind)
			if p.Peer.Key() == selectedKey {
				row = i + 1
			}
		}
	case hubbleMapMode:
		row = w.renderFlowMap(width, row, keep)
	case hubbleConversationMode:
		row = w.renderConversationTable(narrow, width, selectedID, row)
	}
	if w.table.GetRowCount() == 1 {
		put(1, "No observed events; visibility or traffic may be missing")
	}
	if row < 1 {
		row = 1
	}
	if row >= w.table.GetRowCount() {
		row = w.table.GetRowCount() - 1
	}
	w.table.Select(row, col)
	w.table.SetOffset(offR, offC)
	w.SetTitle(" Cilium / Hubble | " + w.mode + " | " + tview.Escape(hubble.Clean(w.scope.Title)) + " ")
}

func (w *HubbleView) setDetail(text string) {
	if w.detail.GetText(false) != text {
		w.detail.SetText(text)
	}
}

func (w *HubbleView) focusContent() {
	if w.mode == modeDetail || w.mode == hubbleHelpMode || w.mode == hubbleStatusDetailMode {
		w.focus(w.detail)
	} else {
		w.focus(w.table)
	}
}

func hubbleNavigation(e *tcell.EventKey) bool {
	switch e.Key() {
	case tcell.KeyUp, tcell.KeyDown, tcell.KeyPgUp, tcell.KeyPgDn, tcell.KeyHome, tcell.KeyEnd:
		return true
	}
	return strings.ContainsRune("jkgG", e.Rune()) && e.Rune() != 0
}

func (w *HubbleView) back(e *tcell.EventKey) *tcell.EventKey {
	switch w.mode {
	case modeDetail:
		w.mode = hubbleConversationMode
		w.table.Select(w.flowRow, 0)
	case hubbleConversationMode:
		if w.drill != nil {
			w.mode = hubbleMapMode
			w.table.Select(w.linkRow, 0)
			break
		}
		w.mode = hubblePeersMode
		w.table.Select(w.peerRow, 0)
	case hubbleMapMode:
		w.mode = hubblePeersMode
		w.table.Select(w.peerRow, 0)
	case hubbleHelpMode:
		w.mode = w.helpReturn
	case hubbleStatusDetailMode:
		w.mode = w.statusReturn
	default:
		if w.app != nil {
			return w.app.PrevCmd(e)
		}
		return nil
	}
	w.render()
	w.focusContent()
	return nil
}

func (w *HubbleView) inspect() *tcell.EventKey {
	w.freeze()
	row, _ := w.table.GetSelection()
	switch w.mode {
	case hubbleMapMode:
		if row > 0 && row <= len(w.links) {
			w.linkRow = row
			key := w.links[row-1].key
			w.drill = &key
			w.mode = hubbleConversationMode
			w.table.Select(1, 0)
		}
	case hubblePeersMode:
		if row > 0 && row <= len(w.peers) {
			w.peerRow = row
			w.peer = w.peers[row-1].Peer
			w.mode = hubbleConversationMode
			w.table.Select(1, 0)
		}
	case hubbleConversationMode:
		if row > 0 && row <= len(w.rows) {
			w.flowRow = row
			w.selected = w.rows[row-1]
			w.mode = modeDetail
		}
	}
	w.render()
	if w.mode == modeDetail {
		w.focus(w.detail)
	}
	return nil
}

func (w *HubbleView) putRow(r int, values ...string) {
	p := w.rowColors
	for c, v := range values {
		if c == 0 && r > 0 {
			v = "  " + v
		}
		cell := tview.NewTableCell(tview.Escape(hubble.Clean(v)))
		color := p.text
		if r == 0 {
			cell.SetSelectable(false).SetAttributes(tcell.AttrBold)
			color = p.category
		} else if w.mode == hubbleConversationMode && (c == 4 || c == 0 && w.table.GetColumnCount() <= 2) {
			switch strings.TrimSpace(v) {
			case hubbleDropped, hubbleError:
				color = p.failure
			case hubbleForwarded:
				color = p.healthy
			default:
				color = p.unknown
			}
		} else if w.mode == hubbleStatusMode && c == 1 {
			switch strings.ToLower(v) {
			case "node_connected", "connected":
				color = p.healthy
			case "node_unavailable", "unavailable", "node_error", "error":
				color = p.failure
			default:
				color = p.unknown
			}
		}
		cell.SetBackgroundColor(p.canvas).SetTextColor(color)
		w.table.SetCell(r, c, cell)
	}
}

func (w *HubbleView) renderConversationTable(narrow bool, width int, selectedID uint64, selectedRow int) int {
	if narrow {
		w.putRow(0, "VERDICT", "OBSERVED FLOW · Enter detail")
	} else {
		w.putRow(0, "TIME", "SOURCE", "DESTINATION", "PROTOCOL", "VERDICT", "ORIGIN")
	}
	oldRows := w.rows
	w.rows = w.rows[:0]
	for i := range w.displayed {
		e := &w.displayed[i]
		if w.matchesConversation(e) && w.query.Match(e) {
			w.rows = append(w.rows, *e)
		}
	}
	if len(w.rows) < len(oldRows) {
		clear(oldRows[len(w.rows):])
	}
	for i := range w.rows {
		e := &w.rows[i]
		if narrow {
			budget := max(3, (width-26)/2)
			w.putRow(i+1, e.Verdict, e.Time.Format("15:04:05")+" "+mapEndpoint(&e.Source, budget)+" -> "+mapEndpoint(&e.Destination, budget))
		} else {
			source, destination := e.Source.String(), e.Destination.String()
			if width >= 80 {
				budget := max(10, (width-58)/2)
				source, destination = ui.Truncate(source, budget), ui.Truncate(destination, budget)
			}
			w.putRow(i+1, e.Time.Format("15:04:05.000"), source, destination,
				fmt.Sprintf("%s %d -> %d", e.Protocol, e.SourcePort, e.DestinationPort), e.Verdict, e.Origin)
		}
		if e.ID == selectedID {
			selectedRow = i + 1
		}
	}
	return selectedRow
}
