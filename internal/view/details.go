// SPDX-License-Identifier: Apache-2.0
// Copyright Authors of K9s
// Modified for k9+; see NOTICE.

package view

import (
	"context"
	"fmt"
	"io"
	"regexp"
	"strings"

	"github.com/derailed/k9s/internal"
	"github.com/derailed/k9s/internal/config"
	"github.com/derailed/k9s/internal/model"
	"github.com/derailed/k9s/internal/ui"
	"github.com/derailed/k9s/internal/view/cmd"
	"github.com/derailed/tcell/v2"
	"github.com/derailed/tview"
	"github.com/sahilm/fuzzy"
	"k8s.io/apimachinery/pkg/labels"
)

const (
	detailsTitleFmt   = "[fg:bg:b] %s([hilite:bg:b]%s[fg:bg:-])[fg:bg:-] "
	contentTXT        = "text"
	contentInspection = "inspection"
	contentYAML       = "yaml"
)

// Details represents a generic text viewer.
type Details struct {
	*tview.Flex

	document                  documentFrame
	text                      *tview.TextView
	actions                   *ui.KeyActions
	app                       *App
	title, subject            string
	cmdBuff                   *model.FishBuff
	model                     *model.Text
	currentRegion, maxRegions int
	searchable                bool
	fullScreen                bool
	contentType               string
	inspectionQuery           string
	preserveSearchScroll      bool
}

// NewDetails returns a details viewer.
func NewDetails(app *App, title, subject, contentType string, searchable bool) *Details {
	d := Details{
		Flex:        tview.NewFlex(),
		text:        tview.NewTextView(),
		app:         app,
		title:       title,
		subject:     subject,
		actions:     ui.NewKeyActions(),
		cmdBuff:     model.NewFishBuff('/', model.FilterBuffer),
		model:       model.NewText(),
		searchable:  searchable,
		contentType: contentType,
	}
	d.AddItem(d.text, 0, 1, true)

	return &d
}

func (*Details) SetCommand(*cmd.Interpreter)            {}
func (*Details) SetFilter(string, bool)                 {}
func (*Details) SetLabelSelector(labels.Selector, bool) {}

// Init initializes the viewer.
func (d *Details) Init(_ context.Context) error {
	if d.title != "" {
		d.SetBorder(true)
	}
	d.text.SetScrollable(true).SetWrap(true).SetRegions(true)
	d.text.SetWordWrap(d.contentType == contentInspection)
	d.text.SetDynamicColors(true)
	d.SetInputCapture(d.keyboard)
	d.SetBorderPadding(0, 0, 1, 1)
	d.updateTitle()

	d.app.Styles.AddListener(d)
	d.StylesChanged(d.app.Styles)
	d.setFullScreen(d.app.Config.K9s.UI.DefaultsToFullScreen)

	d.app.Prompt().SetModel(d.cmdBuff)
	d.cmdBuff.AddListener(d)

	d.bindKeys()
	d.SetInputCapture(d.keyboard)
	d.model.AddListener(d)

	return nil
}

// InCmdMode checks if prompt is active.
func (d *Details) InCmdMode() bool {
	return d.cmdBuff.InCmdMode()
}

// TextChanged notifies the model changed.
func (d *Details) TextChanged(lines []string) {
	d.document.invalidate()
	switch d.contentType {
	case contentInspection:
		d.text.SetText(inspectionMarkup(d.app, strings.Join(lines, "\n")))
	case contentYAML:
		d.text.SetText(colorizeYAML(d.app.Styles.Views().Yaml, strings.Join(lines, "\n")))
	default:
		d.text.SetText(strings.Join(lines, "\n"))
	}
	d.text.ScrollToBeginning()
}

// TextFiltered notifies when the filter changed.
func (d *Details) TextFiltered(lines []string, matches fuzzy.Matches) {
	d.document.invalidate()
	d.currentRegion, d.maxRegions = 0, len(matches)
	ll := linesWithRegions(lines, matches)

	if d.contentType == contentInspection {
		d.text.SetText(enableRegion(inspectionMarkup(d.app, strings.Join(ll, "\n"))))
	} else {
		d.text.SetText(colorizeYAML(d.app.Styles.Views().Yaml, strings.Join(ll, "\n")))
	}
	d.text.Highlight()
	if len(matches) > 0 {
		d.text.Highlight("search_0")
		if !d.preserveSearchScroll {
			d.text.ScrollToHighlight()
		}
	}
}

// BufferChanged indicates the buffer was changed.
func (*Details) BufferChanged(_, _ string) {}

// BufferCompleted indicates input was accepted.
func (d *Details) BufferCompleted(text, _ string) {
	if d.app.lifecycle.requested.Load() {
		return
	}
	if !d.app.IsRunning() {
		d.applyBufferCompleted(text)
		return
	}
	// CmdBuff's debounce runs on a worker. Recheck the current owner and
	// buffer on the UI loop before touching model listeners or native widgets.
	d.app.QueueUpdateDraw(func() {
		if d.app.lifecycle.requested.Load() || !d.app.IsRunning() || text != d.cmdBuff.GetText() {
			return
		}
		owner, ok := d.app.Content.Top().(actionOwner)
		if !ok || owner.Actions() != d.actions {
			return
		}
		d.applyBufferCompleted(text)
	})
}

func (d *Details) applyBufferCompleted(text string) {
	if d.contentType == contentInspection && text == d.inspectionQuery {
		return
	}
	if !d.validSearch(text) {
		return
	}
	if d.contentType == contentInspection {
		d.inspectionQuery = text
	}
	d.model.Filter(text)
	d.updateTitle()
}

// BufferActive indicates the buff activity changed.
func (d *Details) BufferActive(state bool, k model.BufferKind) {
	d.app.BufferActive(state, k)
}

func (d *Details) bindKeys() {
	d.actions.Add(tcell.KeyCtrlO, ui.NewKeyAction("Actions", d.app.actionsCmd, true))
	d.actions.Bulk(ui.KeyMap{
		tcell.KeyEnter:  ui.NewSharedKeyAction("Filter", d.filterCmd, false),
		tcell.KeyEscape: ui.NewKeyAction("Back", d.resetCmd, false),
		ui.KeyQ:         ui.NewKeyAction("Back", d.resetCmd, false),
		tcell.KeyCtrlS:  ui.NewKeyAction("Save", d.saveCmd, false),
		ui.KeyC:         ui.NewKeyAction("Copy", cpCmd(d.app.Flash(), d.text), true),
		ui.KeyF:         ui.NewKeyAction("Toggle FullScreen", d.toggleFullScreenCmd, true),
		ui.KeyN:         ui.NewKeyAction("Next Match", d.nextCmd, true),
		ui.KeyShiftN:    ui.NewKeyAction("Prev Match", d.prevCmd, true),
		ui.KeySlash:     ui.NewSharedKeyAction("Filter Mode", d.activateCmd, false),
		tcell.KeyDelete: ui.NewSharedKeyAction("Erase", d.eraseCmd, false),
	})

	if !d.searchable {
		d.actions.Delete(ui.KeyN, ui.KeyShiftN)
	}
}

func (d *Details) keyboard(evt *tcell.EventKey) *tcell.EventKey {
	if a, ok := d.actions.Get(ui.AsKey(evt)); ok {
		return a.Action(evt)
	}

	return evt
}

// StylesChanged notifies the skin changed.
func (d *Details) StylesChanged(s *config.Styles) {
	row, col := d.text.GetScrollOffset()
	region := d.currentRegion
	d.applyStyles(s)
	d.TextChanged(d.model.Peek())
	if query := d.cmdBuff.GetText(); query != "" && d.validSearch(query) {
		d.preserveSearchScroll = true
		d.model.Filter(query)
		d.preserveSearchScroll = false
		if region >= 0 && region < d.maxRegions {
			d.currentRegion = region
			d.text.Highlight(fmt.Sprintf("search_%d", region))
		}
	}
	d.text.ScrollTo(row, col)
}

func (d *Details) applyStyles(s *config.Styles) {
	p := s.Semantic()
	d.SetBackgroundColor(p.Canvas.Color())
	d.text.SetBackgroundColor(p.Canvas.Color())
	d.text.SetHighlightColor(p.Warning.Color())
	d.text.SetTextColor(config.ReadableForeground(p.Text.Color(), p.Canvas.Color()))
	d.SetTitleColor(p.Focus.Color())
	d.SetBorderFocusColor(p.Focus.Color())
}

// Update updates the view content.
func (d *Details) Update(buff string) *Details {
	d.model.SetText(buff)
	// Recompute the count when an open report switches observations.
	// Tabbed workspaces restore their own per-tab search independently.
	if d.document.bound && !d.cmdBuff.IsActive() && !d.cmdBuff.Empty() {
		d.model.Filter(d.cmdBuff.GetText())
	}

	return d
}

func (d *Details) GetWriter() io.Writer {
	return d.text
}

// SetSubject updates the subject.
func (d *Details) SetSubject(s string) {
	d.subject = s
}

// Actions returns menu actions.
func (d *Details) Actions() *ui.KeyActions {
	return d.actions
}

// Name returns the component name.
func (d *Details) Name() string { return d.title }

// Start starts the view updater.
func (d *Details) Start() {
	d.app.Styles.RemoveListener(d)
	d.app.Styles.AddListener(d)
	d.StylesChanged(d.app.Styles)
}

// Stop terminates the updater.
func (d *Details) Stop() {
	d.app.Styles.RemoveListener(d)
}

// Hints returns menu hints.
func (d *Details) Hints() model.MenuHints {
	return d.actions.Hints()
}

// ExtraHints returns additional hints.
func (d *Details) ExtraHints() map[string]string {
	if d.contentType == contentInspection {
		return map[string]string{"Search": "case-insensitive regex; -f text for fuzzy search. Delete clears; Esc goes back."}
	}
	return nil
}

func (d *Details) nextCmd(evt *tcell.EventKey) *tcell.EventKey {
	if d.cmdBuff.Empty() || d.maxRegions == 0 {
		return evt
	}

	d.currentRegion++
	if d.currentRegion >= d.maxRegions {
		d.currentRegion = 0
	}
	d.text.Highlight(fmt.Sprintf("search_%d", d.currentRegion))
	d.text.ScrollToHighlight()
	d.updateTitle()

	return nil
}

func (d *Details) toggleFullScreenCmd(evt *tcell.EventKey) *tcell.EventKey {
	if d.app.InCmdMode() {
		return evt
	}

	d.setFullScreen(!d.fullScreen)

	return nil
}

func (d *Details) setFullScreen(isFullScreen bool) {
	d.fullScreen = isFullScreen
	d.SetFullScreen(false) // Expand within the content region; destination chrome stays visible.
	d.SetBorder(!isFullScreen)
	if isFullScreen {
		d.SetBorderPadding(0, 0, 0, 0)
	} else {
		d.SetBorderPadding(0, 0, 1, 1)
	}
}

func (d *Details) prevCmd(evt *tcell.EventKey) *tcell.EventKey {
	if d.cmdBuff.Empty() || d.maxRegions == 0 {
		return evt
	}

	d.currentRegion--
	if d.currentRegion < 0 {
		d.currentRegion = d.maxRegions - 1
	}
	d.text.Highlight(fmt.Sprintf("search_%d", d.currentRegion))
	d.text.ScrollToHighlight()
	d.updateTitle()

	return nil
}

func (d *Details) filterCmd(*tcell.EventKey) *tcell.EventKey {
	if !d.validSearch(d.cmdBuff.GetText()) {
		return nil
	}
	if d.contentType == contentInspection {
		d.inspectionQuery = d.cmdBuff.GetText()
	}
	d.model.Filter(d.cmdBuff.GetText())
	d.cmdBuff.SetActive(false)
	d.updateTitle()

	return nil
}

func (d *Details) validSearch(query string) bool {
	if d.contentType != contentInspection {
		return true
	}
	if _, err := inspectionSearchValidation(query); err != nil {
		d.app.Flash().Errf("Invalid inspection regex: %v", err)
		return false
	}
	return true
}

func inspectionSearchValidation(query string) (string, error) {
	if _, isFuzzy := internal.IsFuzzySelector(query); isFuzzy {
		return "fuzzy", nil
	}
	_, err := regexp.Compile(query)
	return "regex", err
}

func (d *Details) activateCmd(evt *tcell.EventKey) *tcell.EventKey {
	if d.app.InCmdMode() {
		return evt
	}
	d.app.ResetPrompt(d.cmdBuff)
	if d.contentType == contentInspection {
		d.app.Prompt().SetFilterValidator(inspectionSearchValidation)
	}

	return nil
}

func (d *Details) eraseCmd(*tcell.EventKey) *tcell.EventKey {
	if !d.cmdBuff.IsActive() {
		return nil
	}
	d.cmdBuff.Delete()

	return nil
}

func (d *Details) resetCmd(evt *tcell.EventKey) *tcell.EventKey {
	if !d.cmdBuff.InCmdMode() {
		d.cmdBuff.Reset()
		return d.app.PrevCmd(evt)
	}

	if d.cmdBuff.GetText() != "" {
		d.model.ClearFilter()
	}
	d.inspectionQuery = ""
	d.cmdBuff.SetActive(false)
	d.cmdBuff.Reset()
	d.updateTitle()

	return nil
}

func (d *Details) saveCmd(*tcell.EventKey) *tcell.EventKey {
	if path, err := saveYAML(d.app.Config.K9s.ContextScreenDumpDir(), d.title, d.text.GetText(true)); err != nil {
		d.app.Flash().Err(err)
	} else {
		d.app.Flash().Infof("Log %s saved successfully!", path)
	}

	return nil
}

func (d *Details) updateTitle() {
	if d.title == "" {
		return
	}
	fmat := fmt.Sprintf(detailsTitleFmt, wbText(d.title), wbText(d.subject))

	var (
		buff   = d.cmdBuff.GetText()
		styles = d.app.Styles.Frame()
	)
	if buff == "" {
		d.SetTitle(ui.SkinTitle(fmat, &styles))
		return
	}

	if d.maxRegions != 0 {
		buff += fmt.Sprintf("[%d:%d]", d.currentRegion+1, d.maxRegions)
	}
	fmat += fmt.Sprintf(ui.SearchFmt, wbText(buff))
	d.SetTitle(ui.SkinTitle(fmat, &styles))
}
