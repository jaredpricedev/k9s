// SPDX-License-Identifier: Apache-2.0
// Modified for k9+; see NOTICE.
package view

import (
	"context"
	"fmt"
	"slices"
	"sort"
	"strings"
	"unicode"

	"github.com/derailed/k9s/internal/client"
	"github.com/derailed/k9s/internal/config"
	"github.com/derailed/k9s/internal/model"
	"github.com/derailed/k9s/internal/ui"
	"github.com/derailed/tcell/v2"
	"github.com/derailed/tview"
	"github.com/mattn/go-runewidth"
)

const actionsCommand = "actions"

// Pins remember only a binding, never a resource, credentials or a handler.
type actionPin struct{ id, shortcut string }

var paletteTabs = []string{"All", "Pinned", ui.ActionInspect, ui.ActionNavigate, ui.ActionFilter, ui.ActionExport, ui.ActionChange}

type paletteAction struct {
	action *ui.ActionDescriptor
	label  string
	pin    actionPin
	rank   int
}
type actionPalette struct {
	*Picker
	owner                        actionOwner
	app                          *App
	path, query                  string
	contextName                  string
	target                       SelectedResourceTarget
	resources, workflows, newTab bool
	guideWidth                   int
	destination                  uint64
	tabs                         []string
	catalog                      []ui.ActionDescriptor
	entries                      []paletteAction
	tab                          int
	availableOnly                bool
	originalCapture              func(*tcell.EventKey) *tcell.EventKey
}

func (p *actionPalette) Init(ctx context.Context) error {
	p.contextName = p.app.Config.ActiveContextName()
	p.destination = p.app.Config.DestinationRevision()
	if err := p.Picker.Init(ctx); err != nil {
		return err
	}
	p.SetInputCapture(p.keyboard)
	p.catalog = p.currentCatalog()
	p.SetHighlightFullLine(true)
	p.SetTitleAlign(tview.AlignLeft)
	p.SetBorderPadding(3, 3, 1, 1)
	p.SetSelectedFunc(func(i int, _, _ string, _ rune) { p.invoke(i) })
	p.refresh()
	return nil
}
func (*actionPalette) Name() string { return actionsCommand }
func (*actionPalette) Hints() model.MenuHints {
	return model.MenuHints{
		{Mnemonic: "type", Description: "Search", Visible: true},
		{Mnemonic: "enter", Description: "Run action", Visible: true},
		{Mnemonic: "esc", Description: "Back", Visible: true},
	}
}

func (p *actionPalette) currentCatalog() []ui.ActionDescriptor {
	if p.resources {
		return p.app.resourceCatalog()
	}
	if p.workflows {
		return p.workflowCatalog()
	}
	return actionCatalog(p.owner, p.app)
}

// Search one snapshot. Re-resolving every resource and capability per keystroke
// is costly on large tables. invoke still validates against the live catalog.
func (p *actionPalette) refresh() {
	p.Clear()
	p.SetOffset(0, 0)
	p.entries = p.entries[:0]
	tab := p.tabs[p.tab]
	query := strings.ToLower(strings.TrimSpace(p.query))
	for i := range p.catalog {
		action := &p.catalog[i]
		pin := actionPin{action.ID, action.Shortcut}
		pinned := p.app.actionPins[pin]
		if !action.Discoverable || p.availableOnly && !action.Available() ||
			tab == "Pinned" && !pinned || p.tab > 1 && tab != action.Category {
			continue
		}
		label := action.Category + " | " + action.Label + "  (" + action.Shortcut + ")"
		if p.workflows {
			label += " " + workflowGuide(action.ID)
		}
		if action.UnavailableReason != "" {
			label += " · " + action.UnavailableReason
		}
		exact := query != "" && (p.workflows && strings.TrimPrefix(action.Shortcut, ":") == query ||
			strings.EqualFold(action.Label, query) || strings.EqualFold(action.Shortcut, query) ||
			slices.ContainsFunc(action.SearchTerms, func(term string) bool { return strings.EqualFold(term, query) }))
		if !exact && !actionMatches(label, query) {
			continue
		}
		rank := 3
		switch {
		case exact:
			rank = 0
		case pinned:
			rank = 1
		case query != "" && strings.HasPrefix(strings.ToLower(action.Label), query):
			rank = 2
		case !action.Available():
			rank = 4
		}
		p.entries = append(p.entries, paletteAction{action: action, label: label, pin: pin, rank: rank})
	}
	sort.SliceStable(p.entries, func(i, j int) bool { return p.entries[i].rank < p.entries[j].rank })
	for _, a := range p.entries {
		p.AddItem(tview.Escape(a.label), "", 0, nil)
	}
	if len(p.entries) == 0 {
		message := "No matching actions. Ctrl-U clears search."
		if p.resources {
			message = "No matching resources. Ctrl-U clears search."
		} else if p.workflows {
			message = "No matching workflows. Ctrl-U clears search."
		}
		if p.resources && len(p.catalog) == 0 {
			message = "No listable resources discovered. Check F2 and :connection."
		}
		if p.tab > 1 && query == "" {
			message = "No results in " + tab + ". Tab changes category."
		}
		if tab == "Pinned" && query == "" {
			message = "No pins here. Use Ctrl-P to pin a result."
		}
		p.AddItem(message, "", 0, nil)
	}
}

func (p *actionPalette) togglePin() {
	index := p.GetCurrentItem()
	if index < 0 || index >= len(p.entries) {
		return
	}
	key := p.entries[index].pin
	if p.app.actionPins == nil {
		p.app.actionPins = make(map[actionPin]bool)
	}
	if p.app.actionPins[key] {
		delete(p.app.actionPins, key)
	} else {
		p.app.actionPins[key] = true
	}
	p.refresh()
	for i, item := range p.entries {
		if item.pin == key {
			index = i
			break
		}
	}
	p.SetCurrentItem(index)
}

// Keep the caller visible around the palette without shrinking the list on
// small terminals. The list itself owns scrolling and the mouse hit boxes.
func (p *actionPalette) SetRect(x, y, width, height int) {
	w, h := min(94, width), min(24, height, max(12, len(p.entries)+9))
	p.guideWidth = 0
	if p.workflows {
		w, h = min(120, width), min(26, height)
		if w >= 105 && h >= 18 {
			p.guideWidth = 38
		}
	}
	p.List.SetRect(x+(width-w)/2, y+(height-h)/2, w, h)
}

func (p *actionPalette) MouseHandler() func(tview.MouseAction, *tcell.EventMouse, func(tview.Primitive)) (bool, tview.Primitive) {
	return func(action tview.MouseAction, event *tcell.EventMouse, setFocus func(tview.Primitive)) (bool, tview.Primitive) {
		if p.guideWidth > 0 {
			x, _, w, _ := p.GetRect()
			click, _ := event.Position()
			if click >= x+w-p.guideWidth-1 {
				return true, nil
			}
		}
		_, capture := p.List.MouseHandler()(action, event, setFocus)
		return true, capture // Never click through to the live resource.
	}
}

func (p *actionPalette) Draw(screen tcell.Screen) {
	x, y, w, h := p.GetRect()
	if w < 8 || h < 3 {
		return
	}
	s := p.app.Styles.Semantic()
	bg := s.Panel.Color()
	p.SetBackgroundColor(bg)
	left, top, wide, tall := p.app.Content.GetRect()
	if wide > 0 && tall > 0 {
		ui.Dim(screen, left, top, wide, tall, &s)
	}
	p.SetBorderColor(s.Focus.Color())
	p.SetBorderFocusColor(s.Focus.Color())
	p.SetMainTextColor(config.ReadableForeground(s.Text.Color(), bg))
	p.SetSelectedBackgroundColor(s.Selected.Color())
	p.SetSelectedTextColor(config.ReadableForeground(s.Text.Color(), s.Selected.Color()))
	width := w - 4 - p.guideWidth
	title, identity := "Actions", p.path
	if p.target.Err() != nil {
		identity = p.owner.Name()
	}
	if resource, ok := p.owner.(ResourceViewer); ok && !p.resources && !p.workflows && resource.GetTable() != nil {
		t := resource.GetTable()
		if marks := t.MarkSummary(); marks != "" {
			identity = "Cursor " + identity
			if i := p.GetCurrentItem(); i >= 0 && i < len(p.entries) {
				switch strings.ToLower(p.entries[i].action.Label) {
				case client.DeleteVerb, "kill", "trigger", "drain", "cordon", "uncordon", "scale", "restart", "copy", "copy namespace":
					identity = marks
					if n, _ := t.MarkCounts(); n == 1 {
						identity += "  " + t.GetSelectedItems()[0]
					}
				}
			}
		}
	}
	if p.resources {
		title, identity = "Resources", p.contextName
		if p.newTab {
			title = "New tab"
		}
	} else if p.workflows {
		title, identity = "Workflows", p.contextName
	}
	p.SetTitle(" [::b]" + title + "[-::-]  " + tview.Escape(ui.Truncate(identity, max(1, w-18))) + " ")
	p.SetTitleColor(config.ReadableForeground(s.Focus.Color(), bg))
	top, bottom := 3, 3
	if h < 12 {
		top, bottom = 2, 2
	}
	if h < 8 {
		top, bottom = 1, 1
	}
	if h < 5 {
		top, bottom = 0, 0
	}
	p.SetBorderPadding(top, bottom, 1, 1+p.guideWidth)
	p.formatRows(width, h-top-bottom-2)
	p.List.Draw(screen)
	if p.guideWidth > 0 {
		p.drawWorkflowGuide(screen, x+w-p.guideWidth-1, y+1, h-2)
	}
	if top > 0 {
		p.drawControls(screen, x, y, width, h, top >= 2)
	}
}

func (p *actionPalette) formatRows(width, visible int) {
	s := p.app.Styles.Semantic()
	current := p.GetCurrentItem()
	// Bound formatting work to visible entries even on clusters with many CRDs.
	offset, _ := p.GetOffset()
	offset = max(0, min(current, max(offset, current-visible+1)))
	p.SetOffset(offset, 0)
	for i := offset; i < min(len(p.entries), offset+visible); i++ {
		entry := p.entries[i]
		a := entry.action
		surface := s.Panel
		marker := " "
		if i == current {
			marker = ">"
			surface = s.Selected
		}
		pin := " "
		if p.app.actionPins[entry.pin] {
			pin = "*"
		}
		category := ""
		if width >= 48 {
			category = fmt.Sprintf("[%s::-]%-10s[-::-]", ui.ReadableTag(s.Category, surface), tview.Escape(a.Category))
		}
		keyWidth := max(1, width/3)
		if p.resources {
			keyWidth = max(keyWidth, width-16-runewidth.StringWidth(a.Label))
		}
		key := ui.Truncate(a.Shortcut, keyWidth)
		fg := s.Focus
		if !a.Available() {
			key = "off  " + key
			fg = s.Muted
		}
		room := width - 4 - tview.TaggedStringWidth(category) - runewidth.StringWidth(key)
		name := ui.Truncate(a.Label, max(1, room))
		gap := strings.Repeat(" ", max(1, room-runewidth.StringWidth(name)+1))
		p.SetItemText(i, marker+pin+" "+category+tview.Escape(name)+gap+"["+ui.ReadableTag(fg, surface)+"::b]"+tview.Escape(key), "")
	}
}

func (p *actionPalette) drawControls(screen tcell.Screen, x, y, width, h int, expanded bool) {
	s := p.app.Styles.Semantic()
	bg := s.Selected.Color()
	for col := range max(0, width) {
		screen.SetContent(x+2+col, y+1, ' ', nil, tcell.StyleDefault.Background(bg))
	}
	current := p.GetCurrentItem()
	write := func(row int, text string, color config.Color) {
		tview.Print(screen, text, x+2, y+row, width, tview.AlignLeft, config.ReadableForeground(color.Color(), bg))
	}
	count := fmt.Sprintf("%d results", len(p.entries))
	if len(p.entries) == 1 {
		count = "1 result"
	}
	if p.availableOnly {
		count += " · available only"
	}
	if runewidth.StringWidth(count) > width-10 {
		count = ""
	}
	search := runewidth.TruncatePrefix(p.query, max(2, width-runewidth.StringWidth(count)-5), "…")
	if search == "" {
		search = ui.Truncate("Type to search", max(1, width-len(count)-5))
	}
	write(1, "[::b]/ "+tview.Escape(search), s.Text)
	tview.Print(screen, count, x+2, y+1, width, tview.AlignRight, config.ReadableForeground(s.Muted.Color(), bg))
	if expanded {
		var tabs string
		for i, tab := range p.tabs {
			if i == p.tab {
				tabs += "[" + ui.ReadableTag(s.Canvas, s.Focus) + ":" + s.Focus.String() + ":b]" + tab + "[-:-:-]  "
			} else {
				tabs += tab + "  "
			}
		}
		if tview.TaggedStringWidth(tabs) > width {
			tabs = "Tab  " + p.tabs[p.tab]
		}
		write(2, tabs, s.Muted)
	}
	if expanded && current >= 0 && current < len(p.entries) {
		a := p.entries[current].action
		detail, fg := a.Label+"    "+a.Shortcut, s.Muted
		if p.resources {
			detail = "Open " + strings.TrimPrefix(a.Shortcut, ":") + " in the current context"
		}
		if p.workflows && p.guideWidth == 0 {
			detail = workflowGuide(a.ID)
		}
		if !a.Available() {
			detail, fg = a.UnavailableReason, s.Warning
		}
		write(h-3, tview.Escape(ui.Truncate(detail, width)), fg)
	}
	guide := "Enter Run   Esc Close   Tab Category   Ctrl-P Pin   Ctrl-A Available"
	if p.resources {
		guide = "Enter Open   Esc Close   Tab Category   Ctrl-P Pin   Ctrl-U Clear"
		if !p.newTab && p.app.tabBrowser() != nil {
			guide = "Enter Open   Ctrl-T New tab   Esc Close   Tab Category   Ctrl-P Pin"
		}
	}
	if width < len(guide) {
		guide = "Enter Run  Esc Close  Tab Group  ^P Pin  ^A Available"
		if p.resources {
			guide = "Enter Open  Esc Close  Tab Group  ^P Pin"
		}
	}
	write(h-2, guide, s.Focus)
}

func (p *actionPalette) keyboard(e *tcell.EventKey) *tcell.EventKey {
	switch e.Key() {
	case tcell.KeyF8:
		if p.workflows {
			p.close()
		}
		return nil
	case tcell.KeyEscape, tcell.KeyCtrlO:
		p.close()
		return nil
	case tcell.KeyTab, tcell.KeyBacktab:
		delta := 1
		if e.Key() == tcell.KeyBacktab {
			delta = -1
		}
		p.tab = (p.tab + len(p.tabs) + delta) % len(p.tabs)
		p.refresh()
		return nil
	case tcell.KeyCtrlT:
		if p.resources && p.app.tabBrowser() != nil {
			p.newTab = true
			p.invoke(p.GetCurrentItem())
		}
		return nil
	case tcell.KeyCtrlU:
		p.query = ""
		p.refresh()
		return nil
	case tcell.KeyCtrlP:
		p.togglePin()
		return nil
	case tcell.KeyCtrlA:
		if p.resources {
			return nil
		}
		p.availableOnly = !p.availableOnly
		p.refresh()
		return nil
	case tcell.KeyEnter:
		p.invoke(p.GetCurrentItem())
		return nil
	case tcell.KeyBackspace, tcell.KeyBackspace2:
		r := []rune(p.query)
		if len(r) > 0 {
			p.query = string(r[:len(r)-1])
		}
		p.refresh()
		return nil
	case tcell.KeyRune:
		if unicode.IsPrint(e.Rune()) && len([]rune(p.query)) < 100 {
			p.query += string(e.Rune())
			p.refresh()
		}
		return nil
	}
	return e
}
func (p *actionPalette) invoke(i int) {
	if i < 0 || i >= len(p.entries) {
		return
	}
	if p.app.Content.Top() != p.owner || p.app.Config.ActiveContextName() != p.contextName ||
		(p.workflows || p.newTab) && p.destination != p.app.Config.DestinationRevision() {
		p.close()
		p.app.Flash().Warn("View or context changed; reopen actions")
		return
	}
	action := *p.entries[i].action
	if !action.Available() {
		p.app.Flash().Warn(action.UnavailableReason)
		return
	}
	// Recompute availability by stable ID before executing. A disabled entry is
	// explanatory and keeps the palette open; it can never run its handler.
	found := false
	catalog := p.currentCatalog()
	for j := range catalog {
		current := &catalog[j]
		if current.ID == action.ID && current.Shortcut == action.Shortcut {
			action, found = *current, true
			break
		}
	}
	if !found {
		p.app.Flash().Warn("Result no longer available. Reopen the picker.")
		return
	}
	if !action.Available() {
		p.app.Flash().Warn(action.UnavailableReason)
		return
	}
	if action.RequiresSelection {
		current := actionTarget(p.owner, p.app.Config.ActiveContextName())
		if p.app.Config.ActiveContextName() != p.contextName || current.GVR != p.target.GVR ||
			current.Path() != p.target.Path() || current.UID != p.target.UID ||
			current.UnavailableReason != p.target.UnavailableReason {
			p.app.Flash().Err(fmt.Errorf("context or selection changed; reopen actions"))
			return
		}
	}
	p.close()
	if p.newTab {
		p.app.openResourceTab(strings.TrimPrefix(action.Shortcut, ":"))
		return
	}
	event := actionEvent(action.Key)
	action.Handler(event)
}

func actionMatches(label, query string) bool {
	label = strings.ToLower(label)
	for _, word := range strings.Fields(strings.ToLower(query)) {
		if !strings.Contains(label, word) {
			return false
		}
	}
	return true
}

func actionEvent(key tcell.Key) *tcell.EventKey {
	if key >= 32 && key <= 126 {
		return tcell.NewEventKey(tcell.KeyRune, rune(key), tcell.ModNone)
	}
	return tcell.NewEventKey(key, 0, tcell.ModNone)
}
