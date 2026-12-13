// Modified for k9+; see NOTICE.
package view

import (
	"fmt"
	"strings"
	"time"

	"github.com/derailed/k9s/internal/client"
	"github.com/derailed/k9s/internal/config"
	"github.com/derailed/k9s/internal/model"
	"github.com/derailed/k9s/internal/ui"
	"github.com/derailed/tcell/v2"
	"github.com/derailed/tview"
)

const pulseNoValue = "--"

func overviewPrint(screen tcell.Screen, text string, x, y, width int, color tcell.Color) {
	if width <= 0 {
		return
	}
	tview.Print(screen, tview.Escape(ui.Truncate(text, width)), x, y, width, tview.AlignLeft, color)
}

func pulseResourceName(gvr *client.GVR) string {
	switch gvr {
	case client.CpuGVR:
		return "CPU metrics"
	case client.MemGVR:
		return "Memory metrics"
	default:
		return gvr.R()
	}
}

func (p *Pulse) resourceRow(gvr *client.GVR, now time.Time) (state, counts string) {
	if gvr == client.CpuGVR || gvr == client.MemGVR {
		sample := p.metricsSample.At(now)
		state = string(sample.State)
		if state == "" {
			state = string(model.HealthLoading)
		}
		if !sample.HasValue() {
			return state, pulseNoValue
		}
		if sample.Source == client.PodMetricsSource {
			if gvr == client.MemGVR {
				return state, fmt.Sprintf("%dMi", p.metricsPoint.Value.CurrentMEM)
			}
			return state, fmt.Sprintf("%dm", p.metricsPoint.Value.CurrentCPU)
		}
		return state, strings.TrimSuffix(ui.CompactMetricPercent(client.MetricSample{}, sample, gvr == client.MemGVR), " stale")
	}
	pt := p.healthPoints[gvr].At(now)
	state, counts = string(pt.State), pulseNoValue
	if state == "" {
		state = string(model.HealthLoading)
	}
	if pt.HasValue() {
		counts = fmt.Sprintf("%d/%d", pt.Total, pt.Faults)
	}
	return state, counts
}

func (p *Pulse) coverageSummary(now time.Time) string {
	counts := make(map[model.HealthState]int)
	total := len(p.chartGVRs) - 2
	for _, gvr := range p.chartGVRs[:total] {
		state := p.healthPoints[gvr].At(now).State
		if state == "" {
			state = model.HealthLoading
		}
		counts[state]++
	}
	readable := counts[model.HealthAvailable] + counts[model.HealthEmpty]
	parts := []string{fmt.Sprintf("Coverage %d/%d read", readable, total)}
	if readable < total {
		parts = append(parts, "partial")
	}
	for _, state := range []model.HealthState{model.HealthDenied, model.HealthUnavailable, model.HealthStale, model.HealthAbsent, model.HealthLoading} {
		if counts[state] > 0 {
			parts = append(parts, fmt.Sprintf("%d %s", counts[state], state))
		}
	}
	return strings.Join(parts, " | ")
}

func (p *Pulse) drawSelectedDetail(screen tcell.Screen, gvr *client.GVR, x, y, width int) {
	overviewPrint(screen, "Selected: "+pulseResourceName(gvr), x, y, width, p.app.Styles.Semantic().Focus.Color())
	if gvr == client.CpuGVR || gvr == client.MemGVR {
		sample, value := ui.MetricDescription(p.metricsSample), pulseMetricText(&p.metricsPoint, gvr == client.MemGVR)
		if p.metricsSample.State == "" {
			sample, value = string(model.HealthLoading), pulseNoValue
		}
		overviewPrint(screen, "Sample: "+sample, x, y+1, width, p.app.Styles.Semantic().Muted.Color())
		overviewPrint(screen, "Value: "+value, x, y+2, width, p.app.Styles.Semantic().Text.Color())
		overviewPrint(screen, "m: complete source and availability", x, y+3, width, p.app.Styles.Semantic().Muted.Color())
		return
	}
	pt := p.healthPoints[gvr].At(time.Now())
	state, counts := p.resourceRow(gvr, time.Now())
	status := "State: " + state
	if pt.Failure != "" {
		status += " / " + string(pt.Failure)
	}
	if pt.HasValue() {
		status += " | total/fault " + counts
	}
	overviewPrint(screen, status, x, y+1, width, p.app.Styles.Semantic().Text.Color())
	source := pt.Source
	if source == "" {
		source = pulseNotCollected
	}
	readTime := pulseNotCollected
	if !pt.ObservedAt.IsZero() {
		readTime = pt.ObservedAt.UTC().Format("15:04:05 UTC")
	}
	overviewPrint(screen, "Source: "+source+" | read "+readTime, x, y+2, width, p.app.Styles.Semantic().Muted.Color())
	next := "s: " + pulseNextCheck(&pt)
	if pt.HasValue() && pt.State != model.HealthStale {
		next = "Enter browse  s inspect source"
		if pt.Faults > 0 {
			next = "Enter browse, then Ctrl-Z for faults"
		}
	}
	if pt.Message != "" {
		next = "s: " + pt.Message
	}
	overviewPrint(screen, next, x, y+3, width, p.app.Styles.Semantic().Unknown.Color())
}

// Focus retains the selected resource across Back and terminal resize.
func (p *Pulse) Focus(delegate func(tview.Primitive)) {
	if len(p.chartGVRs) > 0 {
		delegate(p.charts[p.chartGVRs[p.selectedIndex]])
	}
}

// HasFocus follows the selected chart directly. Grid visibility is populated by
// Grid.Draw, which this responsive renderer intentionally does not call.
func (p *Pulse) HasFocus() bool {
	return len(p.chartGVRs) > 0 && p.charts[p.chartGVRs[p.selectedIndex]].HasFocus()
}

func pulseWide(w, h int) bool { return w >= 110 && h >= 20 }

func (p *Pulse) listBounds(w, h int) (width, rows, start int) {
	width, rows = w, h-8
	if pulseWide(w, h) {
		width, rows = w-max(44, w*2/5), h-4
	}
	start = max(0, p.selectedIndex-rows+1)
	return width, rows, min(start, max(0, len(p.chartGVRs)-rows))
}

func overviewFill(sc tcell.Screen, x, y, w int, color config.Color) {
	style := tcell.StyleDefault.Background(color.Color())
	for i := range w {
		sc.SetContent(x+i, y, ' ', nil, style)
	}
}

func (p *Pulse) Draw(sc tcell.Screen) {
	p.Grid.Box.Draw(sc)
	if ui.DrawTaskSizeNotice(sc, p.Grid.Box) || len(p.chartGVRs) == 0 {
		return
	}
	x, y, w, h := p.GetInnerRect()
	p.selectedIndex = min(max(p.selectedIndex, 0), len(p.chartGVRs)-1)
	list, rows, start := p.listBounds(w, h)
	now := time.Now()
	p.summary(sc, x, y, w, now)
	p.drawRow(sc, x, y+2, list, -1, now)
	for i := 0; i < rows && start+i < len(p.chartGVRs); i++ {
		p.drawRow(sc, x, y+3+i, list, start+i, now)
	}
	selected := p.chartGVRs[p.selectedIndex]
	keys := "Enter browse  F3/F5 issues  s source"
	if w >= 66 {
		keys = "Up/Down select  " + keys + "  m metrics"
	}
	if pulseWide(w, h) {
		p.drawPulsePanel(sc, x+list+1, y+2, w-list-1, h-3, now)
		if !p.app.Config.K9s.UI.NoIcons {
			keys += "  c chart"
		}
	} else {
		for row := range 4 {
			overviewFill(sc, x, y+h-5+row, w, p.app.Styles.Semantic().Panel)
		}
		p.drawSelectedDetail(sc, selected, x+1, y+h-5, w-2)
	}
	overviewPrint(sc, keys, x+1, y+h-1, w-2, p.app.Styles.Semantic().Focus.Color())
}

func (p *Pulse) summary(sc tcell.Screen, x, y, w int, now time.Time) {
	ns := p.model.GetNamespace()
	if ns == "" {
		ns = "all"
	}
	s := p.app.Styles.Semantic()
	read, kinds, faults := 0, 0, 0
	for _, gvr := range p.chartGVRs[:len(p.chartGVRs)-2] {
		pt := p.healthPoints[gvr].At(now)
		if !pt.HasValue() || pt.State == model.HealthStale {
			continue
		}
		read++
		if pt.Faults > 0 {
			kinds++
			faults += pt.Faults
		}
	}
	alert, color := "No current reads", s.Muted
	if read > 0 {
		alert, color = "No reported faults", s.Text
	}
	if faults > 0 {
		alert, color = fmt.Sprintf("Faults %d   Kinds %d", faults, kinds), s.Failure
	}
	position := fmt.Sprintf("%d / %d", p.selectedIndex+1, len(p.chartGVRs))
	pos := w - len(position) - 1
	if w < 58 {
		pos = w - 1
	} else {
		overviewPrint(sc, position, x+pos, y, len(position), s.Muted.Color())
		pos -= 3
	}
	overviewPrint(sc, "Pulses / "+ns, x+1, y, pos-len(alert)-2, s.Focus.Color())
	overviewPrint(sc, alert, x+pos-len(alert), y, len(alert), color.Color())
	coverage := s.Text
	if read < len(p.chartGVRs)-2 {
		coverage = s.Warning
	}
	overviewPrint(sc, p.coverageSummary(now), x+1, y+1, w-2, coverage.Color())
}

func (p *Pulse) drawRow(sc tcell.Screen, x, y, w, index int, now time.Time) {
	s := p.app.Styles.Semantic()
	name, state, counts, trend, delta := "Resource", "Observation", "Total/fault", "Trend", "Change"
	fg, status, bg, trendColor := s.Muted, s.Muted, s.Panel, s.Muted
	if index >= 0 {
		gvr := p.chartGVRs[index]
		name = pulseResourceName(gvr)
		state, counts = p.resourceRow(gvr, now)
		current := state == string(model.HealthAvailable) || state == string(model.HealthEmpty)
		fg, bg = s.Text, s.Canvas
		if index == p.selectedIndex {
			fg, bg = s.Focus, s.Selected
		}
		pt := p.healthPoints[gvr].At(now)
		switch {
		case pt.State == model.HealthAvailable && pt.Faults > 0:
			status = s.Failure
			state = "! flagged"
		case p.issue(gvr, now):
			status = s.Warning
			if len(state) <= 13 {
				state = "! " + state
			}
		case state == string(model.HealthAvailable):
			status = s.Progress
		}
		trend, delta = "", ""
		if current {
			history := p.history[gvr]
			trend = history.spark(min(16, w-63), p.app.Config.K9s.UI.NoIcons)
			trendColor = status
			if gvr != client.CpuGVR && gvr != client.MemGVR {
				delta = history.change()
				if strings.HasPrefix(delta, "-") {
					trendColor = s.Healthy
				}
			}
		}
	}
	overviewFill(sc, x, y, w, bg)
	printCol := func(at, width int, value string, color config.Color) {
		overviewPrint(sc, value, x+at, y, width, config.ReadableForeground(color.Color(), bg.Color()))
	}
	if index == p.selectedIndex {
		printCol(0, 2, "> ", s.Focus)
	}
	tail := 0
	if w >= 68 {
		tail = min(16, w-63) + 9
	}
	countWidth := min(15, max(11, w-tail-43))
	stateStart := w - tail - countWidth - 16
	printCol(2, stateStart-3, name, fg)
	printCol(stateStart, 15, state, status)
	printCol(w-tail-1-min(countWidth, len(counts)), countWidth, counts, status)
	if tail > 0 {
		printCol(w-tail+1, tail-9, trend, trendColor)
		printCol(w-1-min(len(delta), 7), 7, delta, trendColor)
	}
}

func (p *Pulse) drawPulsePanel(sc tcell.Screen, x, y, w, h int, now time.Time) {
	s := p.app.Styles.Semantic()
	for row := range h {
		overviewFill(sc, x, y+row, w, s.Panel)
	}
	x, w = x+1, w-2
	selected := p.chartGVRs[p.selectedIndex]
	p.drawSelectedDetail(sc, selected, x, y, w)
	metric := selected == client.CpuGVR || selected == client.MemGVR
	if p.showChart && !p.app.Config.K9s.UI.NoIcons && (!metric || p.metricsSample.At(now).Fresh()) {
		chart := p.charts[selected]
		if selected != client.CpuGVR && selected != client.MemGVR {
			pt := p.healthPoints[selected].At(now)
			p.updateHealthChart(&pt)
		}
		chart.SetRect(x, y+5, w, h-5)
		chart.Draw(sc)
		return
	}
	overviewPrint(sc, "METRICS", x, y+5, w, s.Focus.Color())
	for i, gvr := range []*client.GVR{client.CpuGVR, client.MemGVR} {
		value := pulseMetricText(&p.metricsPoint, i == 1)
		if p.metricsSample.State == "" {
			value = string(model.HealthLoading)
		}
		overviewPrint(sc, []string{"CPU", "MEM"}[i], x, y+6+i, 4, s.Muted.Color())
		overviewPrint(sc, value, x+5, y+6+i, w-5, s.Text.Color())
		if p.metricsSample.At(now).Fresh() {
			trend := p.history[gvr].spark(w-7-len(value), p.app.Config.K9s.UI.NoIcons)
			tview.Print(sc, trend, x+5, y+6+i, w-5, tview.AlignRight, s.Progress.Color())
		}
	}
	overviewPrint(sc, "ISSUES    F3 next   F5 previous", x, y+9, w, s.Focus.Color())
	row := 10
	for _, gvr := range p.chartGVRs {
		if !p.issue(gvr, now) || row >= h {
			continue
		}
		state, _ := p.resourceRow(gvr, now)
		color := s.Warning
		if pt := p.healthPoints[gvr].At(now); pt.State == model.HealthAvailable {
			state, color = fmt.Sprintf("flagged %d", pt.Faults), s.Failure
		}
		overviewPrint(sc, pulseResourceName(gvr), x, y+row, w-len(state)-1, s.Text.Color())
		overviewPrint(sc, state, x+w-len(state), y+row, len(state), color.Color())
		row++
	}
	if row == 10 {
		overviewPrint(sc, "No reported faults or read failures", x, y+row, w, s.Muted.Color())
	}
}
