// SPDX-License-Identifier: Apache-2.0
// Modified for k9+; see NOTICE.

package view

import (
	"fmt"
	"strings"

	"github.com/derailed/k9s/internal/config"
	"github.com/derailed/k9s/internal/logstream"
	"github.com/derailed/k9s/internal/ui"
	"github.com/derailed/tcell/v2"
	"github.com/derailed/tview"
)

type reviewStat struct {
	label string
	count int
}

// The navigator shares the existing text viewport. The index and counts never
// enter the searchable, copyable report or trigger additional source reads.
type reviewNavigator struct {
	*tview.TextView
	owner        *Details
	labels       []string
	active       *int
	choose       func(int)
	stats        func() []reviewStat
	side         int
	manual, open bool
}

func newReviewNavigator(d *Details, labels []string, active *int, choose func(int), stats func() []reviewStat) *reviewNavigator {
	n := &reviewNavigator{TextView: d.text, owner: d, labels: labels, active: active, choose: choose, stats: stats}
	d.actions.Add(tcell.KeyF4, ui.NewKeyAction("Toggle review summary", func(e *tcell.EventKey) *tcell.EventKey {
		if d.cmdBuff.IsActive() {
			return e
		}
		_, _, width, height := d.GetInnerRect()
		if width < 90 || height < 20 {
			d.app.Flash().Info("Summary needs 90 columns and 20 rows in this view")
			return nil
		}
		n.manual, n.open = true, n.side == 0
		return nil
	}, true))
	return n
}

func (n *reviewNavigator) contentWidth(w, h int) int {
	if n == nil {
		return w
	}
	n.side = 0
	if w >= 90 && h >= 20 && ((!n.manual && w >= 120) || n.manual && n.open) {
		n.side = 30
	}
	return w - n.side
}

func (n *reviewNavigator) SetRect(x, y, w, h int) {
	n.TextView.SetRect(x, y, max(0, w-n.side), h)
}

func (n *reviewNavigator) Draw(screen tcell.Screen) {
	n.TextView.Draw(screen)
	if n.side == 0 {
		return
	}
	x, y, w, h := n.GetRect()
	x += w
	p := n.owner.app.Styles.Semantic()
	fill := func(row int, bg config.Color) {
		for i := range n.side {
			screen.SetContent(x+i, y+row, ' ', nil, tcell.StyleDefault.Background(bg.Color()))
		}
	}
	for i := range h {
		fill(i, p.Panel)
	}
	printRow := func(row int, caption string, fg, bg config.Color) {
		if row < 0 || row >= h {
			return
		}
		tview.Print(screen, tview.Escape(fitInvestigation(caption, n.side-4)), x+2, y+row, n.side-4, tview.AlignLeft, config.ReadableForeground(fg.Color(), bg.Color()))
	}
	printRow(1, "SECTIONS", p.Category, p.Panel)
	for i, label := range n.labels {
		row := i + 2
		if row >= h-1 {
			break
		}
		fg, bg, marker := p.Text, p.Panel, " "
		if i == *n.active {
			fg, bg, marker = p.Focus, p.Selected, ">"
			fill(row, bg)
		}
		printRow(row, fmt.Sprintf("%s %d  %s", marker, i+1, label), fg, bg)
	}
	row := len(n.labels) + 3
	if row+1 < h-1 {
		printRow(row, "RETAINED RECORDS", p.Category, p.Panel)
		stats := n.stats()
		if stats == nil {
			printRow(row+1, "No capture", p.Muted, p.Panel)
		}
		for _, s := range stats {
			row++
			if row >= h-1 {
				break
			}
			printRow(row, fmt.Sprintf("%-18s %6d", s.label, s.count), p.Text, p.Panel)
		}
	}
	printRow(h-1, "F4  Hide summary", p.Muted, p.Panel)
}

func (n *reviewNavigator) MouseHandler() func(tview.MouseAction, *tcell.EventMouse, func(tview.Primitive)) (bool, tview.Primitive) {
	return func(action tview.MouseAction, event *tcell.EventMouse, focus func(tview.Primitive)) (bool, tview.Primitive) {
		x, y, w, h := n.GetRect()
		mx, my := event.Position()
		if mx >= x+w && mx < x+w+n.side && my >= y && my < y+h {
			if action == tview.MouseLeftClick && !n.owner.cmdBuff.IsActive() {
				idx := my - y - 2
				if idx >= 0 && idx < len(n.labels) {
					n.choose(idx)
				}
				if my == y+h-1 {
					n.manual, n.open = true, false
				}
			}
			return true, nil
		}
		return n.TextView.MouseHandler()(action, event, focus)
	}
}

func reviewIdentity(app *App, first, second, status string, width int) string {
	clean := func(s string) string { return strings.NewReplacer("\n", " ", "\t", " ").Replace(logstream.SafeText(s)) }
	return releaseIdentity(app, clean(first), clean(second), clean(status), width)
}

func releaseTabs(app *App, labels []string, active, width int) string {
	if active < 0 || active >= len(labels) {
		return ui.TaskTabs(labels, active, width)
	}
	p := app.Styles.Semantic()
	label := fmt.Sprintf("[%d %s]", active+1, labels[active])
	return strings.Replace(ui.TaskTabs(labels, active, width), tview.Escape(label),
		detailStyled(ui.ReadableTag(p.Focus, p.Panel), "bu", label), 1)
}

func releaseIdentity(app *App, first, second, status string, width int) string {
	p := app.Styles.Semantic()
	color := p.Text
	if strings.HasPrefix(status, "[") || strings.Contains(status, "denied") || strings.Contains(status, "incomplete") ||
		strings.Contains(status, "partial") || strings.Contains(status, "failed") || strings.Contains(status, "Unavailable") {
		color = p.Warning
	}
	return detailStyled(ui.ReadableTag(p.Focus, p.Panel), "b", fitInvestigation(first, width)) + "\n" +
		detailStyled(ui.ReadableTag(p.Muted, p.Panel), "", fitInvestigation(second, width)) + "\n" +
		detailStyled(ui.ReadableTag(color, p.Panel), "", fitInvestigation(status, width))
}

// Reserve the return/help key even when lower-priority hints do not fit.
func releaseKeys(app *App, width int, last string, keys ...string) string {
	p := app.Styles.Semantic()
	result := make([]string, 0, len(keys)+1)
	width -= len(last) + 3
	for _, item := range keys {
		key, description, _ := strings.Cut(item, " ")
		size := len(item)
		if len(result) != 0 {
			size += 3
		}
		if size > width {
			continue
		}
		width -= size
		result = append(result, detailStyled(ui.ReadableTag(p.Focus, p.Panel), "b", key)+" "+description)
	}
	key, description, _ := strings.Cut(last, " ")
	result = append(result, detailStyled(ui.ReadableTag(p.Focus, p.Panel), "b", key)+" "+description)
	return strings.Join(result, "   ")
}

func (v *capacityView) reviewStats() []reviewStat {
	s := v.snapshot
	if s == nil {
		return nil
	}
	return []reviewStat{
		{"Pods", len(s.Pods)},
		{"Nodes", len(s.Nodes)},
		{"Quotas", len(s.Quotas)},
		{"Limit ranges", len(s.LimitRanges)},
		{"Autoscalers", len(s.Autoscalers)},
		{"Recommendations", len(s.Recommendations)},
		{"Source results", len(s.Coverage)},
	}
}

func (v *storageView) reviewStats() []reviewStat {
	s := v.snapshot
	if s == nil {
		return nil
	}
	return []reviewStat{
		{"PVCs", len(s.PVCs)},
		{"PVs", len(s.PVs)},
		{"Classes", len(s.Classes)},
		{"Drivers", len(s.Drivers)},
		{"Attachments", len(s.Attachments)},
		{"Events", len(s.Events)},
		{"Gaps", len(s.Gaps)},
	}
}

func (v *operatorView) reviewStats() []reviewStat {
	s := v.snapshot
	if s == nil {
		return nil
	}
	return []reviewStat{
		{"Conditions", len(s.Conditions)},
		{"Actions", len(s.Actions)},
		{"Schema issues", s.SchemaIssues},
		{"Unsupported", s.UnsupportedConditions},
		{"Source results", len(s.Coverage)},
	}
}

func (v *configurationView) reviewStats() []reviewStat {
	s := v.snapshot
	if s == nil {
		return nil
	}
	return []reviewStat{
		{"References", len(s.References)},
		{"Objects", len(s.Objects)},
		{"Source results", len(s.Coverage)},
	}
}

func (v *backupView) reviewStats() []reviewStat {
	s := v.snapshot
	if s == nil {
		return nil
	}
	return []reviewStat{
		{"Records", len(s.Records)},
		{"Source results", len(s.Coverage)},
	}
}

func (v *gitopsView) reviewStats() []reviewStat {
	s := v.snapshot
	if s == nil {
		return nil
	}
	return []reviewStat{
		{"Nodes", len(s.Nodes)},
		{"Links", len(s.Links)},
		{"Limit notes", len(s.Limits)},
		{"Source results", len(s.Coverage)},
	}
}

func (v *networkReviewView) reviewStats() []reviewStat {
	s := v.snapshot
	if s == nil {
		return nil
	}
	return []reviewStat{
		{"Pods", len(s.Pods)},
		{"Path records", len(s.Items)},
		{"Omitted", s.Omitted},
		{"Source results", len(s.Coverage)},
	}
}

func (v *maintenanceView) reviewStats() []reviewStat {
	s := v.snapshot
	if s == nil {
		return nil
	}
	return []reviewStat{
		{"Pods", len(s.Pods)},
		{"Budgets", len(s.Budgets)},
		{"Source results", len(s.Coverage)},
	}
}
