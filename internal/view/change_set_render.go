// SPDX-License-Identifier: Apache-2.0
// Modified for k9+; see NOTICE.
package view

import (
	"encoding/json"
	"fmt"
	"strings"
	"time"

	"github.com/derailed/k9s/internal/inspect"
	"github.com/derailed/k9s/internal/logstream"
	"github.com/derailed/k9s/internal/review"
	"github.com/derailed/tcell/v2"
	"github.com/derailed/tview"
	"github.com/mattn/go-runewidth"
)

const changeSetNextTab, changeSetPreview = "Tab next", "p preview"

func (v *changeSetView) render() {
	if v.identityBar == nil {
		return
	}
	v.renderChrome()
	if v.activeTab == 0 {
		v.renderRows()
		return
	}
	query, region := v.inspectionQuery, v.currentRegion
	row, col := v.text.GetScrollOffset()
	text := v.tabText()
	if len(text) > inspect.MaxComparisonText {
		text = text[:inspect.MaxComparisonText] + "\nDisplay capped at 256KiB; retained evidence is incomplete here."
	}
	v.Update(tview.Escape(logstream.SafeText(text)))
	if query != "" {
		v.model.Filter(query)
		if region < v.maxRegions {
			v.currentRegion = region
			v.text.Highlight(fmt.Sprintf("search_%d", region))
		}
	}
	v.text.ScrollTo(row, col)
}

func (v *changeSetView) renderChrome() {
	width := max(40, v.width)
	p := v.app.Styles.Semantic()
	for _, item := range []*tview.TextView{v.identityBar, v.tabsBar, v.footer} {
		item.SetBackgroundColor(p.Panel.Color())
		item.SetTextColor(p.Text.Color())
	}
	target := v.SelectedResource()
	identity := "ctx " + v.contextName + " · namespaces " + strings.Join(v.scope.Namespaces, ",")
	if target.Name != "" {
		identity = "ctx " + v.contextName + " · " + target.Path()
	}
	uid := "UID unavailable; prepare exact named identity"
	if target.UID != "" {
		uid = "UID " + string(target.UID)[:min(12, len(target.UID))]
	} else if v.plan != nil && v.focusedEntry >= 0 && v.focusedEntry < len(v.plan.Entries) && v.plan.Entries[v.focusedEntry].ExpectedAbsent {
		uid = "Reviewed named absence; create only"
	}
	sha := v.source.Identity.SHA256
	source := uid + " · SHA " + sha[:min(12, len(sha))]
	state, keys := v.planStatus()
	v.identityBar.SetText(releaseIdentity(v.app, changeSetSingleLine(identity), changeSetSingleLine(source), state, width))
	v.tabsBar.SetText(releaseTabs(v.app, changeSetTabs, v.activeTab, width))
	v.footer.SetText(releaseKeys(v.app, width, "Esc back", keys...))
}

// A plan can outlive a search. Count selected entries in the complete plan
// and in the last Plan tab projection so a hidden target cannot look absent.
func (v *changeSetView) planSelection() (selected, hidden int) {
	for _, picked := range v.selected {
		if picked {
			selected++
		}
	}
	hidden = selected
	for _, index := range v.rows {
		if v.selected[index] {
			hidden--
		}
	}
	return selected, hidden
}

func (v *changeSetView) planStatus() (status string, hints []string) {
	browse := []string{changeSetNextTab, releaseSearch, "5 evidence"}
	switch {
	case !v.destinationCurrent():
		return "[~] Destination changed · reopen review", browse
	case v.app.Config.IsReadOnly():
		return "READ ONLY · preview / apply unavailable", browse
	case v.loading:
		return "[~] Server dry-run pending · nothing persisted", []string{"x cancel", "5 evidence"}
	case v.task != nil:
		receipt := v.task.receipt()
		if !receipt.Ended.IsZero() {
			return fmt.Sprintf("Task #%d finished · 4 Outcomes for each target", receipt.ID), []string{"4 outcomes", "r receipt", changeSetPreview}
		}
		return fmt.Sprintf("Task #%d · 4 Outcomes for progress", receipt.ID), []string{"r receipt", "x cancel remaining", "4 outcomes"}
	case v.plan == nil:
		return "NOT SUBMITTED · preview required", []string{changeSetPreview, changeSetNextTab, releaseSearch}
	case !time.Now().Before(v.plan.ExpiresAt):
		return "[~] Preview expired · prepare again", []string{changeSetPreview, changeSetNextTab}
	}

	selected, hidden := v.planSelection()
	state := fmt.Sprintf("%d selected", selected)
	if hidden > 0 {
		state = fmt.Sprintf("[~] %d selected · %d hidden", selected, hidden)
	}
	state += " · preview expires " + v.plan.ExpiresAt.UTC().Format(releaseTimeUTC) + " · non-atomic"
	switch {
	case v.activeTab != 0:
		return state, []string{"1 plan", "g source", "o rollout", releaseSearch}
	case len(v.rows) == 0:
		return state, []string{releaseSearch, changeSetNextTab}
	case selected == 0:
		return state, []string{"Space select", "Enter changes", "m all eligible", releaseSearch}
	default:
		return state, []string{"Space select", "Enter changes", "a review apply", releaseSearch}
	}
}

func (v *changeSetView) renderRows() {
	p := v.app.Styles.Semantic()
	v.table.Clear()
	v.rows = nil
	width := max(40, v.width)
	headings := []string{"Pick / target", "Preview"}
	if width >= 80 {
		headings = append(headings, "Fields", "Precondition")
	}
	for column, heading := range headings {
		v.table.SetCell(0, column, tview.NewTableCell(heading).SetSelectable(false).SetAttributes(tcell.AttrBold).
			SetBackgroundColor(p.Panel.Color()).SetTextColor(p.Focus.Color()))
	}
	count := len(v.initial)
	if v.plan != nil {
		count = len(v.plan.Entries)
	}
	query := strings.ToLower(v.inspectionQuery)
	selectedRow := 1
	for index := range count {
		entry := v.rowEntry(index)
		label := entry.Identity.Kind + " " + entry.Identity.Namespace + "/" + entry.Identity.Name
		if query != "" && !strings.Contains(strings.ToLower(label+" "+entry.State+" "+entry.Reason), query) {
			continue
		}
		v.rows = append(v.rows, index)
		row := len(v.rows)
		if index == v.focusedEntry {
			selectedRow = row
		}
		v.renderPlanEntry(entry, row, index, label, width)
	}
	if len(v.rows) == 0 {
		// An empty projection has no actionable cursor. Keep prior marks for
		// the explicit batch, but never toggle a hidden row with Space.
		v.focusedEntry = -1
		v.table.SetCell(1, 0, tview.NewTableCell("No matches · / edit search").SetSelectable(false))
		v.renderChrome()
	} else {
		v.table.Select(selectedRow, 0)
	}
}

func (v *changeSetView) renderPlanEntry(entry *review.ChangeSetEntry, row, index int, label string, width int) {
	p := v.app.Styles.Semantic()
	picked := "[ ] "
	if v.selected[index] {
		picked = "[x] "
	}
	state, color := entry.State, p.Warning
	switch {
	case v.plan == nil:
		picked, state, color = "    ", "NOT PREPARED", p.Muted
	case state == review.ChangeSetPrepared:
		state, color = "PREVIEW ACCEPTED", p.Progress
	case state == review.ChangeSetBlocked:
		state = "SOURCE REVIEW"
	case state == review.StateDenied || state == review.StateStale:
		color = p.Failure
	}
	nameWidth := width - 19
	if width >= 80 {
		nameWidth = width - 48
	}
	// Preserve the resource name even when the kind and namespace are long.
	label = changeSetSingleLine(label)
	if runewidth.StringWidth(label) > nameWidth-len(picked) {
		_, path, _ := strings.Cut(label, " ")
		limit := nameWidth - len(picked)
		if room := limit - runewidth.StringWidth(path) - 1; room >= 3 {
			label = fitInvestigation(changeSetSingleLine(entry.Identity.Kind), room) + " " + path
		} else {
			label = runewidth.TruncatePrefix(path, limit, "…")
		}
	}
	name := tview.Escape(picked + label)
	v.table.SetCell(row, 0, tview.NewTableCell(name).SetExpansion(1).SetMaxWidth(nameWidth).SetTextColor(p.Text.Color()))
	v.table.SetCell(row, 1, tview.NewTableCell(tview.Escape(changeSetSingleLine(state))).SetMaxWidth(16).SetTextColor(color.Color()))
	if width >= 80 {
		v.table.SetCell(row, 2, tview.NewTableCell(fmt.Sprintf("%d", len(entry.Intent.Changes))).SetAlign(tview.AlignRight).SetTextColor(p.Text.Color()))
		precondition := "UID/RV unknown"
		if entry.ExpectedAbsent {
			precondition = "named absence"
		} else if entry.Identity.UID != "" {
			precondition = "UID " + string(entry.Identity.UID)[:min(8, len(entry.Identity.UID))] + " RV " + entry.ResourceVersion
		}
		v.table.SetCell(row, 3, tview.NewTableCell(tview.Escape(precondition)).SetMaxWidth(21).SetTextColor(p.Muted.Color()))
	}
}

func (v *changeSetView) rowEntry(index int) *review.ChangeSetEntry {
	if v.plan != nil {
		return &v.plan.Entries[index]
	}
	initial := &v.initial[index]
	return &review.ChangeSetEntry{Identity: initial.Identity, State: initial.State, Reason: initial.Reason, Document: initial.Document, Intent: initial.Intent}
}

func (v *changeSetView) tabText() string {
	if v.activeTab == 3 {
		return v.outcomesText()
	}
	if v.activeTab == 4 {
		return v.evidenceText()
	}
	if v.plan == nil {
		return "NO EXECUTABLE PREVIEW\n" + v.notice + "\n\np explicitly prepares strict server dry-run; no automatic write.\nEsc returns to the retained source review."
	}
	if v.focusedEntry < 0 || v.focusedEntry >= len(v.plan.Entries) {
		return "Select a target in Plan first."
	}
	entry := &v.plan.Entries[v.focusedEntry]
	var text strings.Builder
	if v.activeTab == 2 {
		fmt.Fprintf(&text, "OWNERSHIP ROUTING\n%s\n%s\n\n", entry.Policy.Route, entry.Policy.Reason)
		if entry.Ownership != nil {
			text.WriteString(entry.Ownership.Render(1))
			text.WriteString("\nSOURCE REVIEW\n")
			text.WriteString(entry.Ownership.Render(2))
		}
		text.WriteString("\ng reviews the selected live identity with supported native ownership/source evidence.\n" +
			"Source/Git changes require explicit source selection and review; no inferred repo path, branch substitution or automatic controller action.")
		return text.String()
	}
	fmt.Fprintf(&text, "REVIEWED TARGET CHANGES\n%s %s/%s · %s\n%s\n", entry.Identity.Kind, entry.Identity.Namespace, entry.Identity.Name, entry.State, entry.Reason)
	for _, change := range entry.Intent.Changes {
		fmt.Fprintf(&text, "\n%s %s\n  live: %s\n  authored: %s\n", change.Kind, change.Path, change.Before, change.After)
	}
	if len(entry.Intent.Changes) == 0 {
		text.WriteString("\nNo differences in the declared fields reviewed. Omitted/sensitive fields do not establish full equality.\n")
	}
	text.WriteString("\nADMISSION / DEFAULTING PROJECTION (DRY RUN)\n")
	for _, change := range entry.Projection.Changes {
		before, after := comparisonValues(change.Before, change.After)
		fmt.Fprintf(&text, "%s %s\n  live: %s\n  preview: %s\n", change.Kind, change.Path, before, after)
	}
	fmt.Fprintf(&text, "\nPRECONDITIONS\n%s · UID %s · RV %s · generation %d\nPrepared %s · expires %s\n",
		entry.Request, entry.Identity.UID, entry.ResourceVersion, entry.Generation,
		entry.PreparedAt.UTC().Format(time.RFC3339), v.plan.ExpiresAt.UTC().Format(time.RFC3339))
	text.WriteString("UNREVIEWED\n")
	for _, omitted := range entry.Intent.Unreviewed {
		text.WriteString(omitted + "\n")
	}
	text.WriteString("Raw authored payload remains private; full-object application requires acknowledgment. No pruning, force transfer or batch atomicity.\n")
	return text.String()
}
func (v *changeSetView) outcomesText() string {
	if v.task == nil {
		return "PER-TARGET OPERATION OUTCOMES\nNOT SUBMITTED\n" + v.notice + "\n\nApply needs selection and a separate explicit acknowledgment. No batch atomicity.\n"
	}
	receipt := v.task.receipt()
	return "PER-TARGET OPERATION OUTCOMES\n" + operationReceiptText(receipt, 1, 1) + "\n" +
		"o reads the selected native controller outcome separately. OBSERVED here describes API object fields only.\n"
}
func (v *changeSetView) evidenceText() string {
	value := any(v.plan)
	if v.plan == nil {
		value = struct {
			Source  review.SourceIdentity
			Scope   review.Scope
			Entries []review.Entry
		}{v.source.Identity, v.scope, v.initial}
	}
	data, err := json.MarshalIndent(value, "", "  ")
	if err != nil {
		return "Retained change-set evidence unavailable"
	}
	return "RETAINED CHANGE-SET EVIDENCE\n" + v.notice + "\n" + string(data) +
		"\nSource and each observation keep independent identity/time. Raw objects and Secret values excluded."
}
