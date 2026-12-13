// SPDX-License-Identifier: Apache-2.0
// Modified for k9+; see NOTICE.
package view

import (
	"fmt"
	"strings"

	"github.com/derailed/k9s/internal/config"
	"github.com/derailed/k9s/internal/ui"
	"github.com/derailed/tview"
)

const (
	dailyCritical = "CRITICAL"
	dailyWarning  = "WARNING"
)

// Reuse the focused widgets across resizes. A side pane must leave space for
// all table fields, including namespace and the reason for the finding.
func (w *dailyWorkspace) layoutWorkspace(width, height int) {
	w.viewportWidth, w.viewportHeight = width, height
	w.paneWidth = 0
	w.table.SetBorderPadding(0, 0, 2, 0)
	w.Flex.Clear().SetDirection(tview.FlexRow).AddItem(w.header, 4, 0, false)
	w.detail.SetDynamicColors(true).SetWrap(true).SetWordWrap(true).SetScrollable(true)
	w.detail.SetBorderPadding(0, 0, 0, 0)
	if width >= 120 && height >= 20 {
		w.paneWidth = min(48, width/3)
		w.detail.SetBorderPadding(0, 0, 2, 1)
		body := tview.NewFlex().SetDirection(tview.FlexColumn)
		body.AddItem(w.table, 0, 1, true).AddItem(w.detail, w.paneWidth, 0, false)
		w.AddItem(body, 0, 1, true)
	} else {
		w.AddItem(w.table, 0, 1, true).AddItem(w.detail, 3, 0, false)
	}
	w.AddItem(w.footer, 1, 0, false)
	if w.prompting {
		w.AddItem(w.prompt, 1, 0, true)
	}
	w.table.SetSelectionChangedFunc(func(int, int) { w.renderDetail(); w.renderFooter() })
}

func workspaceHeading(text string, fg, bg config.Color) string {
	return "[" + ui.ReadableTag(fg, bg) + "::b]" + tview.Escape(text) + "[-::-]"
}

func (w *dailyWorkspace) drawWorkspaceHeading(title, status, notice string, gaps, width int) {
	p := w.app.Styles.Semantic()
	tabs := ui.TaskTabs(dailyWorkspaceLabels, w.tabIndex(), width)
	active := fmt.Sprintf("[%d %s]", w.tabIndex()+1, dailyWorkspaceLabels[w.tabIndex()])
	tabs = strings.Replace(tabs, tview.Escape(active), workspaceHeading(active, p.Focus, p.Canvas), 1)
	color := p.Text
	if gaps > 0 {
		color = p.Warning
	}
	if width >= 100 && !w.localEvidenceMode() {
		critical, warning := 0, 0
		for i := range w.snapshot.Findings {
			switch strings.ToUpper(w.snapshot.Findings[i].Severity) {
			case dailyCritical:
				critical++
			case dailyWarning:
				warning++
			}
		}
		if critical+warning > 0 {
			status += fmt.Sprintf("   Critical %d   Warning %d", critical, warning)
		}
	}
	w.header.SetText(strings.Join([]string{
		workspaceHeading("Workspace", p.Focus, p.Canvas) + "   " + workspaceHeading(fitInvestigation(title, width-12), p.Text, p.Canvas),
		workspaceHeading(fitInvestigation(status, width), color, p.Canvas),
		tview.Escape(fitInvestigation(notice, width)),
		tabs,
	}, "\n"))
}

// The pane never follows a name across a recreation. Only findings in the
// retained snapshot with the same captured UID are shown alongside a row.
func (w *dailyWorkspace) workspaceInspector(row *dailyWorkspaceRow) string {
	p := w.app.Styles.Semantic()
	heading := func(label string) string { return workspaceHeading(label, p.Focus, p.Panel) }
	title := func(label string) string { return workspaceHeading(label, p.Text, p.Panel) }
	lines := []string{heading("SELECTION")}
	if row.ref != nil {
		ref := row.ref
		lines = append(lines, title(ref.Namespace+"/"+ref.Name), tview.Escape(ref.GVR))
	}
	switch w.mode {
	case dailyWorkspaceScopesMode:
		lines = append(lines, title(row.scopeName), tview.Escape("Context  "+row.cells[2]), "", heading("NAMESPACES"), tview.Escape(row.cells[3]))
		if row.cells[4] != "" {
			lines = append(lines, heading("SELECTOR"), tview.Escape(row.cells[4]))
		}
		if row.cells[2] != w.contextName {
			lines = append(lines, "", workspaceHeading("Switch context with :ctx", p.Warning, p.Panel))
		}
	case dailyWorkspaceCoverageMode:
		lines = append(lines, title(row.cells[1]), tview.Escape("Namespace  "+row.cells[2]), "", heading("COVERAGE"), title(row.cells[0]))
	case dailyWorkspaceActivityMode, dailyWorkspaceHistoryMode:
		if row.ref == nil {
			lines = append(lines, title(row.cells[2]))
		}
		lines = append(lines, "", heading(row.cells[0]+"  "+row.cells[1]+" UTC"), title(row.cells[3]))
	case dailyWorkspaceQueueMode:
		color := p.Category
		switch row.cells[0] {
		case dailyCritical:
			color = p.Failure
		case dailyWarning:
			color = p.Warning
		}
		lines = append(lines, "", workspaceHeading(row.cells[0], color, p.Panel), title(row.cells[4]))
	default:
		lines = append(lines, "", heading(statusCol), title(row.cells[3]))
	}
	if row.detail != "" {
		lines = append(lines, tview.Escape(row.detail))
	}
	if related := w.relatedFindings(row); len(related) > 0 {
		lines = append(lines, "", heading("SAME UID IN SNAPSHOT"))
		lines = append(lines, related...)
	}
	if row.ref != nil && row.ref.UID != "" {
		lines = append(lines, "", heading("CAPTURED UID"), tview.Escape(row.ref.UID))
	}
	return strings.Join(lines, "\n")
}

func (w *dailyWorkspace) relatedFindings(row *dailyWorkspaceRow) []string {
	if row.ref == nil || row.ref.UID == "" {
		return nil
	}
	var related []string
	for _, idx := range w.findingsByRef[dailyWorkspaceRefKey(row.ref)] {
		f := &w.snapshot.Findings[idx]
		if w.mode == dailyWorkspaceQueueMode && row.cells[4] == f.Reason {
			continue
		}
		related = append(related, tview.Escape(strings.ToUpper(f.Severity)+"  "+f.Reason))
	}
	return related
}
