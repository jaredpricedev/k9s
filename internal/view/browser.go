// SPDX-License-Identifier: Apache-2.0
// Copyright Authors of K9s
// Modified for k9+; see NOTICE.

package view

import (
	"context"
	"fmt"
	"log/slog"
	"sort"
	"strconv"
	"strings"
	"sync"
	"sync/atomic"
	"time"

	"github.com/derailed/k9s/internal"
	"github.com/derailed/k9s/internal/client"
	"github.com/derailed/k9s/internal/config"
	"github.com/derailed/k9s/internal/config/data"
	"github.com/derailed/k9s/internal/dao"
	"github.com/derailed/k9s/internal/model"
	"github.com/derailed/k9s/internal/model1"
	"github.com/derailed/k9s/internal/slogs"
	"github.com/derailed/k9s/internal/ui"
	"github.com/derailed/k9s/internal/ui/dialog"
	"github.com/derailed/k9s/internal/view/cmd"
	"github.com/derailed/tcell/v2"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
	"k8s.io/apimachinery/pkg/apis/meta/v1/unstructured"
	"k8s.io/apimachinery/pkg/labels"
	"k8s.io/apimachinery/pkg/util/sets"
)

// Browser represents a generic resource browser.
type Browser struct {
	*Table

	namespaces            map[int]string
	meta                  *metav1.APIResource
	accessor              dao.Accessor
	contextFn             ContextFunc
	cancelFn              context.CancelFunc
	mx                    sync.RWMutex
	updating              bool
	firstView             atomic.Int32
	filterSelectorChanged bool
	watchGeneration       atomic.Uint64
	watchListener         *browserWatchListener
	sessionSelection      *SelectedResourceTarget
	instance              string
}

// NewBrowser returns a new browser.
func NewBrowser(gvr *client.GVR) ResourceViewer {
	b := &Browser{
		Table: NewTable(gvr),
	}
	b.Table.browser = b
	return b
}

func (b *Browser) setUpdating(f bool) {
	b.mx.Lock()
	defer b.mx.Unlock()
	b.updating = f
}

func (b *Browser) getUpdating() bool {
	b.mx.RLock()
	defer b.mx.RUnlock()
	return b.updating
}

// SetCommand sets the current command.
func (b *Browser) SetCommand(i *cmd.Interpreter) {
	b.GetTable().SetCommand(i)
}

// Init watches all running pods in given namespace.
func (b *Browser) Init(ctx context.Context) error {
	var err error

	b.meta, err = dao.MetaAccess.MetaFor(b.GVR())
	if err != nil {
		return err
	}
	b.GetTable().SetColorerFn(model.ColorerFor(b.GVR()))

	if e := b.Table.Init(ctx); e != nil {
		return e
	}
	ns := client.CleanseNamespace(b.app.Config.ActiveNamespace())
	if dao.IsK8sMeta(b.meta) && b.app.ConOK() {
		if _, e := b.app.factory.CanForResource(ns, b.GVR(), client.ListAccess); e != nil {
			return e
		}
	}
	if b.App().IsRunning() {
		b.app.CmdBuff().Reset()
	}
	b.SetReadOnly(b.app.Config.IsReadOnly())
	b.SetNoIcon(b.app.Config.K9s.UI.NoIcons)
	fullTitle := b.app.Config.K9s.UI.UseFullGVRTitle
	if (dao.IsCRD(b.meta) || b.GVR().G() == client.PmxGVR.G()) && !fullTitle {
		for _, other := range dao.MetaAccess.AllGVRs() {
			if other.R() == b.GVR().R() && other.String() != b.GVR().String() {
				fullTitle = true
				break
			}
		}
	}
	b.SetFullGVR(fullTitle)

	// These read models expose stable row IDs and display columns, but
	// their synthetic rows have no Kubernetes UID for native mutations.
	native := !dao.IsK9sMeta(b.meta)
	if g := b.GVR().String(); native || g == client.HmGVR.String() || g == client.HmhGVR.String() || g == client.FluxGVR.String() {
		b.EnableExplorer()
		b.bindQuickLook()
		if dao.IsK8sMeta(b.meta) {
			b.bindResourceTabs()
			if b.GVR().String() == client.PodGVR.String() && !b.app.Config.K9s.IsHeadless() {
				b.TogglePodBoard()
			}
		}
		if native {
			b.MarkUID = func(path string) string {
				return string(selectedResourceForPath(b, b.app.Config.ActiveContextName(), path).UID)
			}
		}
		b.bindExplorer(b.Actions())
	}
	b.bindKeys(b.Actions())
	for _, f := range b.bindKeysFn {
		f(b.Actions())
	}
	b.accessor, err = dao.AccessorFor(b.app.factory, b.GVR())
	if err != nil {
		return err
	}

	b.setNamespace(ns)
	row, _ := b.GetSelection()
	if row == 0 && b.GetRowCount() > 0 {
		b.Select(1, 0)
	}
	b.GetModel().SetRefreshRate(b.App().Config.K9s.RefreshDuration())

	b.CmdBuff().SetSuggestionFn(b.suggestFilter())

	return nil
}

// InCmdMode checks if prompt is active.
func (b *Browser) InCmdMode() bool {
	return b.CmdBuff().InCmdMode()
}

func (b *Browser) suggestFilter() model.SuggestionFunc {
	return func(s string) (entries sort.StringSlice) {
		if s == "" {
			if b.App().filterHistory.Empty() {
				return
			}
			return b.App().filterHistory.List()
		}

		s = strings.ToLower(s)
		for _, h := range b.App().filterHistory.List() {
			if s == h {
				continue
			}
			if strings.HasPrefix(h, s) {
				entries = append(entries, strings.Replace(h, s, "", 1))
			}
		}
		return
	}
}

func (b *Browser) bindExplorer(actions *ui.KeyActions) {
	if b.GVR().String() == client.PodGVR.String() {
		actions.Add(tcell.KeyF6, ui.NewKeyAction("Pod board", func(*tcell.EventKey) *tcell.EventKey {
			b.TogglePodBoard()
			return nil
		}, false))
		next := ui.NewKeyAction("Next node", func(*tcell.EventKey) *tcell.EventKey {
			if reason := b.NextNodeAvailability(); reason != "" {
				b.App().Flash().Info(reason)
			} else {
				b.NextPodNode()
			}
			return nil
		}, false)
		next.Availability = b.NextNodeAvailability
		actions.Add(tcell.KeyF7, next)
	}
	// Retry must also work when the initial watch never returned any rows.
	actions.Add(tcell.KeyCtrlR, ui.NewKeyAction("Refresh", b.refreshCmd, false))
	for key, label := range map[tcell.Key]string{tcell.KeyF3: "Next fault", tcell.KeyF5: "Previous fault"} {
		action := ui.NewKeyAction(label, func(*tcell.EventKey) *tcell.EventKey {
			if reason := b.FaultAvailability(); reason != "" {
				b.App().Flash().Info(reason)
			} else {
				b.JumpFault(key == tcell.KeyF5)
			}
			return nil
		}, false)
		action.Availability = b.FaultAvailability
		actions.Add(key, action)
	}
	inspector := ui.NewKeyAction("Toggle inspector", func(*tcell.EventKey) *tcell.EventKey {
		if reason := b.InspectorAvailability(); reason != "" {
			b.App().Flash().Info(reason)
		} else {
			b.ToggleInspector()
		}
		return nil
	}, false)
	inspector.Availability = b.InspectorAvailability
	actions.Add(tcell.KeyF4, inspector)
}

func (b *Browser) bindKeys(aa *ui.KeyActions) {
	if hubbleResource(b.GVR()) {
		aa.Add(ui.KeyShiftH, ui.NewKeyAction("Hubble Peers", b.hubbleCmd, true))
	}
	aa.Bulk(ui.KeyMap{
		tcell.KeyEscape: ui.NewSharedKeyAction("Filter Reset", b.resetCmd, false),
		ui.KeyQ:         ui.NewSharedKeyAction("Filter Reset", b.resetCmd, false),
		tcell.KeyEnter:  ui.NewSharedKeyAction("Filter", b.filterCmd, false),
		tcell.KeyHelp:   ui.NewSharedKeyAction("Help", b.helpCmd, false),
	})
}

// SetInstance sets a single instance view.
func (b *Browser) SetInstance(path string) {
	b.instance = path
	b.GetModel().SetInstance(path)
}

// Start initializes browser updates.
func (b *Browser) Start() {
	ns := b.app.Config.ActiveNamespace()
	if n := b.GetModel().GetNamespace(); !client.IsClusterScoped(n) {
		ns = n
	}
	if err := b.app.switchNS(ns); err != nil {
		slog.Error("Unable to switch namespace", slogs.Error, err)
	}

	b.Stop()
	b.firstView.Store(0) // Reset first view counter on each start
	listener := &browserWatchListener{browser: b, model: b.GetModel(), generation: b.watchGeneration.Load()}
	b.mx.Lock()
	b.watchListener = listener
	b.mx.Unlock()
	listener.model.AddListener(listener)
	b.Table.Start()
	if !dao.IsK9sMeta(b.meta) {
		b.UpdateTitle()
		b.SetLoadFailed(false)
	}
	b.CmdBuff().AddListener(b)
	generation, source := listener.generation, listener.model
	if err := source.Watch(b.prepareContext()); err != nil {
		b.SetLoadFailed(true)
		go func() {
			time.Sleep(500 * time.Millisecond)
			b.app.QueueUpdateDraw(func() {
				if !b.watchCurrent(generation, source) {
					return
				}
				b.App().Flash().Errf("Watcher failed for %s -- %s", b.GVR(), err)
			})
		}()
	}
}

// Stop terminates browser updates.
func (b *Browser) Stop() {
	b.watchGeneration.Add(1)
	b.mx.Lock()
	if b.cancelFn != nil {
		b.cancelFn()
		b.cancelFn = nil
	}
	listener := b.watchListener
	b.watchListener = nil
	b.mx.Unlock()
	if listener != nil {
		listener.model.RemoveListener(listener)
	}
	b.CmdBuff().RemoveListener(b)
	b.Table.Stop()
}

func (b *Browser) SetFilter(s string, wipe bool) {
	b.CmdBuff().SetText(s, "", wipe)
}

func (b *Browser) SetLabelSelector(sel labels.Selector, wipe bool) {
	if sel != nil {
		b.CmdBuff().SetText(sel.String(), "", wipe)
	}
	b.GetModel().SetLabelSelector(sel)
}

// BufferChanged indicates the buffer was changed.
func (*Browser) BufferChanged(_, _ string) {}

// BufferCompleted indicates input was accepted.
func (b *Browser) BufferCompleted(text, _ string) {
	if b.CmdBuff().IsActive() {
		return
	}
	if _, err := model1.ValidateResourceFilter(text); err != nil {
		return
	}
	selector := labels.Everything()
	if internal.IsLabelSelector(text) {
		var err error
		if selector, err = ui.ExtractLabelSelector(text); err != nil {
			return
		}
	}
	previous := b.GetModel().GetLabelSelector()
	changed := previous == nil && selector.String() != "" || previous != nil && previous.String() != selector.String()
	b.GetModel().SetLabelSelector(selector)
	b.mx.Lock()
	b.filterSelectorChanged = b.filterSelectorChanged || changed
	b.mx.Unlock()
}

// BufferActive indicates the buff activity changed.
func (b *Browser) BufferActive(state bool, _ model.BufferKind) {
	if state {
		return
	}
	if _, err := model1.ValidateResourceFilter(b.CmdBuff().GetText()); err != nil {
		return
	}
	// Regex, inverse and fuzzy queries operate on retained model data. Only a
	// changed label selector needs to regenerate the model's resource set.
	text := b.CmdBuff().GetText()
	b.BufferCompleted(text, "")
	b.mx.Lock()
	selectorChanged := b.filterSelectorChanged
	b.filterSelectorChanged = false
	b.mx.Unlock()
	if !selectorChanged {
		b.app.QueueUpdate(func() {
			if b.GetRowCount() > 1 {
				b.App().filterHistory.Push(text)
			}
		})
		return
	}
	// Watcher callbacks may run before the table's deactivation listener.
	// They must project the accepted selector, rather than an older draft.
	b.EndFilter()
	if err := b.GetModel().Refresh(b.GetContext()); err != nil {
		slog.Error("Model refresh failed",
			slogs.GVR, b.GVR(),
			slogs.Error, err,
		)
	}
	mdata := b.GetModel().Peek()
	cdata := b.Update(mdata, b.App().Conn().HasMetrics())
	b.app.QueueUpdateDraw(func() {
		if b.getUpdating() {
			return
		}
		b.setUpdating(true)
		defer b.setUpdating(false)
		b.SetLoadFailed(false)
		b.UpdateUI(cdata, mdata)
		if b.GetRowCount() > 1 {
			b.App().filterHistory.Push(b.CmdBuff().GetText())
		}
	})
}

func (b *Browser) prepareContext() context.Context {
	ctx := b.defaultContext()

	b.mx.Lock()
	if b.cancelFn != nil {
		b.cancelFn()
	}
	ctx, b.cancelFn = context.WithCancel(ctx)
	b.mx.Unlock()

	if b.contextFn != nil {
		ctx = b.contextFn(ctx)
	}
	if path, ok := ctx.Value(internal.KeyPath).(string); ok && path != "" {
		b.Path = path
	}
	b.mx.Lock()
	b.SetContext(ctx)
	b.mx.Unlock()

	return ctx
}

func (b *Browser) refresh() {
	b.Start()
}

// Name returns the component name.
func (b *Browser) Name() string { return b.meta.Kind }

// SetContextFn populates a custom context.
func (b *Browser) SetContextFn(f ContextFunc) { b.contextFn = f }

// GetTable returns the underlying table.
func (b *Browser) GetTable() *Table { return b.Table }

// Aliases returns all available aliases.
func (b *Browser) Aliases() sets.Set[string] {
	return aliases(b.meta, b.app.command.AliasesFor(client.NewGVRFromMeta(b.meta)))
}

// ----------------------------------------------------------------------------
// Model Protocol...

// TableNoData notifies view no data is available.
func (b *Browser) TableNoData(mdata *model1.TableData) {
	b.tableNoData(mdata, b.watchGeneration.Load(), b.GetModel())
}

func (b *Browser) tableNoData(mdata *model1.TableData, generation uint64, source ui.Tabular) {
	var cancel context.CancelFunc
	b.mx.RLock()
	cancel = b.cancelFn
	b.mx.RUnlock()

	if cancel == nil || !b.app.IsRunning() {
		return
	}
	// Skip warning on first view (likely during initialization)
	if b.firstView.Load() == 0 || mdata.HeaderCount() == 0 {
		b.firstView.Add(1)
		return
	}

	hasMetrics := b.app.Conn().HasMetrics()
	b.app.QueueUpdateDraw(func() {
		if !b.watchCurrent(generation, source) || !b.app.ConOK() {
			return
		}
		// Read the current factory only on the dispatcher, after validating the
		// captured subscription. A reconnect may have replaced the old cache.
		if synced, err := b.cacheSynced(); !synced {
			if err != nil {
				b.app.Flash().Warnf("Unable to sync %s: %s", b.GVR(), err)
				return
			}
			b.app.Flash().Infof("Synchronizing %s in %q namespace...", b.GVR(), client.PrintNamespace(b.GetNamespace()))
			return
		}
		if b.getUpdating() {
			return
		}
		b.setUpdating(true)
		defer b.setUpdating(false)
		if b.GetColumnCount() == 0 {
			b.app.Flash().Warnf("No resources found for %s in %q namespace", b.GVR(), client.PrintNamespace(b.GetNamespace()))
		}
		b.refreshActions()
		cdata := b.Update(mdata, hasMetrics)
		b.SetLoadFailed(false)
		b.UpdateUI(cdata, mdata)
		b.restoreSessionSelection()
	})
}

// TableDataChanged notifies view new data is available.
func (b *Browser) TableDataChanged(mdata *model1.TableData) {
	b.tableDataChanged(mdata, b.watchGeneration.Load(), b.GetModel())
}

func (b *Browser) tableDataChanged(mdata *model1.TableData, generation uint64, source ui.Tabular) {
	var cancel context.CancelFunc
	b.mx.RLock()
	cancel = b.cancelFn
	b.mx.RUnlock()

	if cancel == nil || !b.app.IsRunning() {
		return
	}

	hasMetrics := b.app.Conn().HasMetrics()
	b.app.QueueUpdateDraw(func() {
		if !b.watchCurrent(generation, source) {
			return
		}
		if b.getUpdating() {
			return
		}
		b.setUpdating(true)
		defer b.setUpdating(false)
		if b.GetColumnCount() == 0 {
			if client.IsClusterScoped(b.GetNamespace()) {
				b.app.Flash().Infof("Viewing %s...", b.GVR())
			} else {
				b.app.Flash().Infof("Viewing %s in namespace %s", b.GVR(), client.PrintNamespace(b.GetNamespace()))
			}
		}
		b.refreshActions()
		cdata := b.Update(mdata, hasMetrics)
		b.UpdateUI(cdata, mdata)
		b.restoreSessionSelection()
	})
}

// TableLoadFailed notifies view something went south.
func (b *Browser) TableLoadFailed(err error) {
	b.tableLoadFailed(err, b.watchGeneration.Load(), b.GetModel())
}

func (b *Browser) tableLoadFailed(err error, generation uint64, source ui.Tabular) {
	b.app.QueueUpdateDraw(func() {
		if !b.watchCurrent(generation, source) {
			return
		}
		b.SetLoadFailed(true)
		b.app.Flash().Err(err)
		b.App().ClearStatus(false)
	})
}

// ----------------------------------------------------------------------------
// Actions...

func (b *Browser) nsWarpCmd(*tcell.EventKey) *tcell.EventKey {
	path := b.GetTable().GetSelectedItem()
	if path == "" {
		return nil
	}

	o, err := b.app.factory.Get(b.GVR(), path, true, nil)
	if err != nil {
		return nil
	}
	u, ok := o.(*unstructured.Unstructured)
	if !ok {
		return nil
	}
	b.App().gotoResource(b.GVR().String()+" "+u.GetNamespace(), "", true, true)

	return nil
}

func (b *Browser) viewCmd(evt *tcell.EventKey) *tcell.EventKey {
	path := b.GetSelectedItem()
	if path == "" {
		return evt
	}
	if reason := nativeRelationshipReason(b.GetTable(), b.GVR(), path, false); reason != "" {
		b.app.Flash().Errf("%s", reason)
		return nil
	}

	v := NewLiveView(b.app, yamlAction, model.NewYAML(b.GVR(), path))
	if err := v.app.inject(v, false); err != nil {
		v.app.Flash().Err(err)
	}

	return nil
}

func (b *Browser) helpCmd(evt *tcell.EventKey) *tcell.EventKey {
	if b.CmdBuff().InCmdMode() {
		return nil
	}

	return evt
}

func (b *Browser) resetCmd(evt *tcell.EventKey) *tcell.EventKey {
	if !b.CmdBuff().InCmdMode() {
		hasFilter := !b.CmdBuff().Empty()
		b.CmdBuff().ClearText(false)
		if hasFilter {
			b.GetModel().SetLabelSelector(labels.Everything())
			b.Refresh()
		}
		return b.App().PrevCmd(evt)
	}

	b.CmdBuff().Reset()
	if internal.IsLabelSelector(b.CmdBuff().GetText()) {
		b.Start()
	}
	b.Refresh()

	return nil
}

func (b *Browser) filterCmd(evt *tcell.EventKey) *tcell.EventKey {
	if !b.CmdBuff().IsActive() {
		return evt
	}

	b.CmdBuff().SetActive(false)
	if internal.IsLabelSelector(b.CmdBuff().GetText()) {
		b.Start()
		return nil
	}
	b.Refresh()

	return nil
}

func (b *Browser) enterCmd(evt *tcell.EventKey) *tcell.EventKey {
	path := b.GetSelectedItem()
	if b.filterCmd(evt) == nil || path == "" {
		return nil
	}
	if _, reason := relatedSelectionReason(b.GetTable(), b.GVR(), path); reason != "" {
		b.app.Flash().Errf("%s", reason)
		return nil
	}

	// Check for custom jump rules first
	if rule, ok := b.App().CustomJumps().GetRule(b.GVR()); ok {
		if err := customJump(b.app, b.GVR(), path, rule); err != nil {
			b.app.Flash().Errf("Custom jump failed: %s", err)
		}
		return nil
	}

	// Fall back to default behavior
	f := describeResource
	if b.enterFn != nil {
		f = b.enterFn
	} else if reason := nativeRelationshipReason(b.GetTable(), b.GVR(), path, false); reason != "" {
		b.app.Flash().Errf("%s", reason)
		return nil
	}
	f(b.app, b.GetModel(), b.GVR(), path)

	return nil
}

func (b *Browser) refreshCmd(*tcell.EventKey) *tcell.EventKey {
	b.app.Flash().Info("Refreshing...")
	b.refresh()

	return nil
}

func (b *Browser) deleteCmd(evt *tcell.EventKey) *tcell.EventKey {
	selections := b.GetSelectedItems()
	if len(selections) == 0 {
		return evt
	}

	{
		msg := fmt.Sprintf("Delete %s %s?", b.GVR().R(), selections[0])
		if len(selections) > 1 {
			msg = fmt.Sprintf("Delete %d marked %s?", len(selections), b.GVR())
		}
		msg += hiddenMarkWarning(b.GetTable())
		if !dao.IsK8sMeta(b.meta) {
			b.simpleDelete(selections, msg)
			return nil
		}
		b.resourceDelete(selections, msg)
	}

	return nil
}

func hiddenMarkWarning(t *Table) string {
	if _, hidden := t.MarkCounts(); hidden > 0 {
		return fmt.Sprintf("\nWarning: %d marked outside the current results", hidden)
	}
	return ""
}

func (b *Browser) describeCmd(evt *tcell.EventKey) *tcell.EventKey {
	path := b.GetSelectedItem()
	if path == "" {
		return evt
	}
	if reason := nativeRelationshipReason(b.GetTable(), b.GVR(), path, false); reason != "" {
		b.app.Flash().Errf("%s", reason)
		return nil
	}
	describeResource(b.app, b.GetModel(), b.GVR(), path)

	return nil
}

func (b *Browser) editCmd(evt *tcell.EventKey) *tcell.EventKey {
	if b.app.Config.IsReadOnly() {
		return evt
	}
	path := b.GetSelectedItem()
	if path == "" {
		return evt
	}
	if reason := nativeRelationshipReason(b.GetTable(), b.GVR(), path, true); reason != "" {
		b.app.Flash().Errf("%s", reason)
		return nil
	}

	target := resolveSelectedResource(b, b.app.Config.ActiveContextName())
	if err := checkOperationTarget(&target); err != nil {
		b.app.Flash().Err(err)
		return nil
	}
	args := []string{nativeEditCommand, target.GVR.FQN(target.Name)}
	if target.Namespace != "" {
		args = append(args, "-n", target.Namespace)
	}
	plugin := &config.Plugin{Command: nativeKubectlCommand, Args: args, Description: "Edit " + operationResourceName(&target), Dangerous: true}
	invocation, err := capturePluginInvocation(b, plugin)
	if err != nil {
		b.app.Flash().Err(err)
		return nil
	}
	invocation.requiredVerbs = []string{client.GetVerb, client.PatchVerb}
	invocation.execute(nil)
	return nil
}

func (b *Browser) switchNamespaceCmd(evt *tcell.EventKey) *tcell.EventKey {
	i, err := strconv.Atoi(string(evt.Rune()))
	if err != nil {
		slog.Error("Unable to convert keystroke", slogs.Error, err)
		return nil
	}
	ns := b.namespaces[i]

	if err := b.canSwitchNamespace(ns); err != nil {
		b.App().Flash().Err(err)
		return nil
	}

	if err := b.app.switchNS(ns); err != nil {
		b.App().Flash().Err(err)
		return nil
	}
	b.setNamespace(ns)
	if client.IsClusterScoped(ns) {
		b.app.Flash().Infof("Viewing %s...", b.GVR())
	} else {
		b.app.Flash().Infof("Viewing %s in namespace `%s`...", b.GVR(), client.PrintNamespace(ns))
	}
	b.refresh()
	b.UpdateTitle()
	b.SelectRow(1, 0, true)
	b.app.CmdBuff().Reset()
	if err := b.app.Config.SetActiveNamespace(b.GetModel().GetNamespace()); err != nil {
		slog.Error("Unable to set active namespace during ns switch", slogs.Error, err)
	}

	return nil
}

func (b *Browser) canSwitchNamespace(ns string) error {
	if dao.IsK9sMeta(b.meta) {
		// Combined views authorize each underlying resource when listing it.
		return nil
	}
	auth, err := b.App().factory.Client().CanI(ns, b.GVR(), "", client.ListAccess)
	if err != nil {
		return err
	}
	if !auth {
		return fmt.Errorf("access denied for user on: %s/%s", ns, b.GVR())
	}
	return nil
}

func (b *Browser) cacheSynced() (bool, error) {
	if dao.IsK9sMeta(b.meta) {
		return true, nil
	}
	return b.app.factory.HasSynced(b.GVR(), b.GetNamespace())
}

// ----------------------------------------------------------------------------
// Helpers...

func (b *Browser) setNamespace(ns string) {
	ns = client.CleanseNamespace(ns)
	if b.GetModel().InNamespace(ns) {
		return
	}
	if !b.meta.Namespaced {
		ns = client.ClusterScope
	}
	b.GetModel().SetNamespace(ns)
	b.GetTable().ClearMarks()
}

func (b *Browser) defaultContext() context.Context {
	ctx := context.WithValue(context.Background(), internal.KeyFactory, b.app.factory)
	ctx = context.WithValue(ctx, internal.KeyGVR, b.GVR())
	ctx = context.WithValue(ctx, internal.KeyPath, b.Path)
	if internal.IsLabelSelector(b.CommittedFilter()) {
		if sel, err := ui.ExtractLabelSelector(b.CommittedFilter()); err == nil {
			ctx = context.WithValue(ctx, internal.KeyLabels, sel)
		}
	}
	ctx = context.WithValue(ctx, internal.KeyNamespace, client.CleanseNamespace(b.App().Config.ActiveNamespace()))
	ctx = context.WithValue(ctx, internal.KeyWithMetrics, b.app.factory.Client().HasMetrics())

	return ctx
}

func (b *Browser) refreshActions() {
	if top := b.App().Content.Top(); top != nil && top.Name() != b.Name() {
		return
	}
	aa := ui.NewKeyActionsFromMap(ui.KeyMap{
		ui.KeyC:        ui.NewKeyAction("Copy", b.cpCmd, false),
		tcell.KeyEnter: ui.NewKeyAction("View", b.enterCmd, false),
		tcell.KeyCtrlR: ui.NewKeyAction("Refresh", b.refreshCmd, false),
	})
	enter, _ := aa.Get(tcell.KeyEnter)
	enter.Availability = b.nativeEnterReason
	aa.Add(tcell.KeyEnter, enter)

	if b.app.ConOK() {
		b.namespaceActions(aa)
		if !b.app.Config.IsReadOnly() {
			if client.Can(b.meta.Verbs, "edit") {
				aa.Add(ui.KeyE, b.nativeRelationshipAction(ui.NewKeyActionWithOpts("Edit", b.editCmd,
					ui.ActionOpts{
						Visible:   true,
						Dangerous: true,
					}), true))
			}
			if client.Can(b.meta.Verbs, "delete") {
				aa.Add(tcell.KeyCtrlD, ui.NewKeyActionWithOpts("Delete", b.deleteCmd,
					ui.ActionOpts{
						Visible:   true,
						Dangerous: true,
					}))
			}
		} else {
			b.Actions().ClearDanger()
		}
	}
	if !dao.IsK9sMeta(b.meta) {
		aa.Add(ui.KeyY, b.nativeRelationshipAction(ui.NewKeyAction(yamlAction, b.viewCmd, true), false))
		aa.Add(ui.KeyD, b.nativeRelationshipAction(ui.NewKeyAction("Describe", b.describeCmd, true), false))
	}
	for _, f := range b.bindKeysFn {
		f(aa)
	}
	b.Actions().Merge(aa)

	if err := pluginActions(b, b.Actions()); err != nil {
		slog.Warn("Plugins load failed", slogs.Error, err)
		b.app.Logo().Warn("Plugins load failed!")
	}
	if err := hotKeyActions(b, b.Actions()); err != nil {
		slog.Warn("Hotkeys load failed", slogs.Error, err)
		b.app.Logo().Warn("HotKeys load failed!")
	}
	if b.app.Content.GetPrimitive(quickLookPage) == nil {
		b.app.Menu().HydrateMenu(b.Hints())
	}
}

func (b *Browser) namespaceActions(aa *ui.KeyActions) {
	if !b.meta.Namespaced || b.GetTable().Path != "" {
		return
	}
	aa.Add(ui.KeyN, ui.NewKeyAction("Copy Namespace", b.cpNsCmd, false))
	if b.meta.Namespaced {
		aa.Add(ui.KeyW, ui.NewKeyAction("Warp To Namespace", b.nsWarpCmd, true))
	}

	b.namespaces = make(map[int]string, data.MaxFavoritesNS)
	var index int
	if ok, _ := b.app.Conn().CanI(client.NamespaceAll, client.NsGVR, "", client.ListAccess); ok {
		aa.Add(ui.Key0, ui.NewKeyAction(client.NamespaceAll, b.switchNamespaceCmd, true))
		b.namespaces[0] = client.NamespaceAll
		index = 1
	}
	favNamespaces := b.app.Config.FavNamespaces()
	for _, ns := range favNamespaces {
		if ns == client.NamespaceAll {
			continue
		}
		if numKey, ok := ui.NumKeys[index]; ok {
			aa.Add(numKey, ui.NewKeyAction(ns, b.switchNamespaceCmd, true))
			b.namespaces[index] = ns
			index++
		} else {
			slog.Warn("No number key available for favorite namespace. Skipping...",
				slogs.Namespace, ns,
				slogs.Index, index,
				slogs.Max, len(favNamespaces),
			)
			break
		}
	}
}

func (b *Browser) simpleDelete(selections []string, msg string) {
	if b.GVR() == client.HmGVR {
		b.guardedHelmDelete(selections)
		return
	}
	if len(selections) > maxOperationTargets {
		b.app.Flash().Errf("select at most %d resources per operation", maxOperationTargets)
		return
	}
	session, err := captureOperationScreen(b)
	if err != nil {
		b.app.Flash().Err(err)
		return
	}
	nuker, err := captureSyntheticDelete(b, session.context)
	if err != nil {
		b.app.Flash().Err(err)
		return
	}
	// File and Helm rows have native identities rather than Kubernetes UIDs.
	targets := make([]SelectedResourceTarget, 0, len(selections))
	for _, path := range selections {
		targets = append(targets, SelectedResourceTarget{Context: session.context, GVR: b.GVR(), Name: path})
	}
	d := b.app.Styles.Dialog()
	msg += fmt.Sprintf("\nContext: %s\n%s", session.context, strings.Join(selections, "\n"))
	dialog.ShowConfirm(&d, b.app.Content.Pages, "Confirm Delete", msg, func() {
		if !session.confirm() {
			return
		}
		b.ShowDeleted()
		session.submit("Delete", targets, func(ctx context.Context, target SelectedResourceTarget) error {
			if b.GVR() == client.HmGVR || b.GVR() == client.HmhGVR {
				ctx = observeHelmOperation(ctx)
			} else {
				operationBeginWrite(ctx)
			}
			err := nuker.Delete(ctx, target.Path(), nil, dao.DefaultGrace)
			if err == nil {
				operationAcceptWrite(ctx, "native delete "+target.Path())
			}
			return err
		}, func(target SelectedResourceTarget) {
			if b.GVR() == client.PfGVR {
				b.app.factory.DeleteForwarder(target.Path())
			}
			b.GetTable().DeleteMark(target.Path())
		})
	}, func() {})
}

func (b *Browser) resourceDelete(selections []string, msg string) {
	session, err := captureOperation(b)
	if err != nil {
		b.app.Flash().Err(err)
		return
	}
	targets, err := captureOperationTargets(b, session.context, selections)
	if err != nil {
		b.app.Flash().Err(err)
		return
	}
	msg += fmt.Sprintf("\nContext: %s\n%s\n\nAPI acceptance starts deletion; finalizers may keep the resource visible.", session.context, operationDestination(targets))
	okFn := func(propagation *metav1.DeletionPropagation, force bool) {
		if !session.confirm() {
			return
		}
		var policy *metav1.DeletionPropagation
		if propagation != nil {
			p := *propagation
			policy = &p
		}
		grace := dao.DefaultGrace
		if force {
			grace = dao.ForceGrace
		}
		b.ShowDeleted()
		session.submit("Delete", targets, func(ctx context.Context, target SelectedResourceTarget) error {
			return session.delete(ctx, target, policy, grace)
		}, func(target SelectedResourceTarget) {
			b.app.factory.DeleteForwarder(target.Path())
			b.GetTable().DeleteMark(target.Path())
		})
	}
	d := b.app.Styles.Dialog()
	dialog.ShowDelete(&d, b.app.Content.Pages, msg, okFn, func() {})
}
