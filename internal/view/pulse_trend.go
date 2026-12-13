// SPDX-License-Identifier: Apache-2.0
// Modified for k9+; see NOTICE.

package view

import (
	"fmt"
	"slices"
	"strings"
	"time"

	"github.com/derailed/k9s/internal/client"
	"github.com/derailed/k9s/internal/model"
	"github.com/derailed/tcell/v2"
	"github.com/derailed/tview"
)

const pulseHistoryLimit = 24

// Readings are ordered by observation time. A reconnect may replay a metric
// series, and a failed read may retain its last value. Neither is a new point.
type pulseTrend struct {
	last   time.Time
	values []int64
}

func (p *Pulse) observe(gvr *client.GVR, at time.Time, value int64) {
	if p.history == nil {
		p.history = make(map[*client.GVR]pulseTrend)
	}
	history := p.history[gvr]
	if !at.After(history.last) {
		return
	}
	history.last = at
	if len(history.values) == pulseHistoryLimit {
		history.values = history.values[1:]
	}
	history.values = append(history.values, value)
	p.history[gvr] = history
}

// Scale each row independently, leaving a distinct mark for measured zero.
func (t pulseTrend) spark(width int, ascii bool) string {
	if width < 1 || len(t.values) == 0 {
		return ""
	}
	values := t.values[max(0, len(t.values)-width):]
	peak := max(int64(1), slices.Max(values))
	steps := []rune("·▁▂▃▄▅▆▇█")
	if ascii {
		steps = []rune(".:-=+*oO#")
	}
	var out strings.Builder
	for _, n := range values {
		i := 0
		if n > 0 {
			i = 1 + int(7*float64(n)/float64(peak))
		}
		out.WriteRune(steps[i])
	}
	return out.String()
}

func (t pulseTrend) change() string {
	n := len(t.values)
	if n < 2 {
		return ""
	}
	delta := t.values[n-1] - t.values[n-2]
	if delta == 0 {
		return "="
	}
	return fmt.Sprintf("%+d", delta)
}

func (p *Pulse) issueCmd(step int) func(*tcell.EventKey) *tcell.EventKey {
	return func(*tcell.EventKey) *tcell.EventKey {
		now := time.Now()
		n := len(p.chartGVRs)
		for offset := 1; offset <= n; offset++ {
			i := (p.selectedIndex + step*offset + n) % n
			if p.issue(p.chartGVRs[i], now) {
				p.selectChart(i)
				return nil
			}
		}
		p.app.Flash().Info("No reported faults or read failures")
		return nil
	}
}

func (p *Pulse) issue(gvr *client.GVR, now time.Time) bool {
	if gvr == client.CpuGVR || gvr == client.MemGVR {
		state := p.metricsSample.At(now).State
		return state != "" && state != client.MetricsAvailable
	}
	pt := p.healthPoints[gvr].At(now)
	switch pt.State {
	case model.HealthAvailable, model.HealthEmpty:
		return pt.HasValue() && pt.Faults > 0
	case model.HealthLoading, "":
		return false
	default:
		return true
	}
}

func (p *Pulse) selectChart(index int) {
	p.selectedIndex = index
	p.app.SetFocus(p.charts[p.chartGVRs[index]])
}

func (p *Pulse) chartCmd(*tcell.EventKey) *tcell.EventKey {
	_, _, w, h := p.GetInnerRect()
	if p.app.Config.K9s.UI.NoIcons {
		p.app.Flash().Info("Graphical charts are disabled in text-only mode")
		return nil
	}
	if !pulseWide(w, h) {
		p.app.Flash().Info("Charts need 110 columns and 20 content rows")
		return nil
	}
	p.showChart = !p.showChart
	return nil
}

// The responsive list owns its visible rows, rather than the underlying grid
// of legacy chart widgets which are retained for native keyboard focus.
func (p *Pulse) MouseHandler() func(tview.MouseAction, *tcell.EventMouse, func(tview.Primitive)) (bool, tview.Primitive) {
	return func(action tview.MouseAction, ev *tcell.EventMouse, _ func(tview.Primitive)) (bool, tview.Primitive) {
		x, y, w, h := p.GetInnerRect()
		mx, my := ev.Position()
		if !p.InRect(mx, my) || len(p.chartGVRs) == 0 || w < 40 || h < 12 {
			return false, nil
		}
		list, rows, start := p.listBounds(w, h)
		switch action {
		case tview.MouseLeftClick:
			row := my - y - 3
			if mx < x+list && row >= 0 && row < rows && start+row < len(p.chartGVRs) {
				p.selectChart(start + row)
			}
		case tview.MouseScrollUp:
			p.selectChart(max(0, p.selectedIndex-1))
		case tview.MouseScrollDown:
			p.selectChart(min(len(p.chartGVRs)-1, p.selectedIndex+1))
		}
		return true, nil
	}
}
