// SPDX-License-Identifier: Apache-2.0
// Modified for k9+; see NOTICE.
package view

import (
	"context"
	"fmt"
	"sort"
	"strings"
	"time"

	"github.com/derailed/k9s/internal/client"
	"github.com/derailed/k9s/internal/config"
	"github.com/derailed/k9s/internal/inspect"
	"github.com/derailed/k9s/internal/model"
	"github.com/derailed/k9s/internal/ui"
	"github.com/derailed/tcell/v2"
	"github.com/derailed/tview"
	corev1 "k8s.io/api/core/v1"
	apierrors "k8s.io/apimachinery/pkg/api/errors"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
	"k8s.io/apimachinery/pkg/apis/meta/v1/unstructured"
	"k8s.io/apimachinery/pkg/fields"
	"k8s.io/apimachinery/pkg/types"
)

const (
	tlsCommand          = "tls"
	troubleshootCommand = "troubleshoot"
)

type inspectionSnapshot struct {
	Text          string
	UID           types.UID
	CapturedAt    time.Time
	Investigation *inspect.Investigation
}

type inspectionReturnDestination struct {
	sourceNamespace, destinationNamespace string
	revision                              uint64
	ancestors                             []inspectionReturnOwnership
}

type inspectionReturnOwnership struct {
	inspector   *inspectionDetails
	destination *inspectionReturnDestination
	revision    uint64
}

// inspectionDetails cancels on exit and never updates a replaced screen.
type inspectionDetails struct {
	*Details
	cancel               context.CancelFunc
	generation           uint64
	contextName          string
	returnDestination    *inspectionReturnDestination
	secretPath           string
	target               SelectedResourceTarget
	connection           client.Connection
	snapshot             inspectionSnapshot
	displayEvidence      string
	messagesCompact      bool
	loader               func(context.Context) (string, error)
	snapshotLoader       func(context.Context, SelectedResourceTarget) (inspectionSnapshot, error)
	related              func(context.Context, SelectedResourceTarget) ([]inspectionReference, error)
	identityBar, tabsBar *tview.TextView
	activeTab            int
	tabStates            [6]investigationTabState
	beforeTimeline       int
	overviewWidth        int
	refreshFailure       string
}

func (d *inspectionDetails) SelectedResource() SelectedResourceTarget { return d.target }

func (d *inspectionDetails) Stop() {
	d.cmdBuff.RemoveListener(d)
	d.generation++
	if d.cancel != nil {
		d.cancel()
		d.cancel = nil
	}
	d.app.Styles.RemoveListener(d)
	d.Details.Stop()
}

func (c *Command) investigationCommand(name string) {
	if name == actionsCommand {
		c.app.actionsCmd(nil)
		return
	}
	v, ok := c.app.Content.Top().(actionOwner)
	if !ok {
		c.app.Flash().Err(fmt.Errorf("open a resource list first"))
		return
	}
	target := actionTarget(v, c.app.Config.ActiveContextName())
	c.app.openTargetInspection(target, name)
}

//nolint:gocritic // Opening captures an immutable identity value for asynchronous inspection.
func (a *App) openTargetInspection(target SelectedResourceTarget, name string) {
	if err := target.Err(); err != nil {
		a.Flash().Err(err)
		return
	}
	if target.Context != a.Config.ActiveContextName() {
		a.Flash().Warn("Context changed; reopen inspection")
		return
	}
	timeline := name == timelineCommand
	if timeline {
		name = troubleshootCommand
	}
	d := &inspectionDetails{Details: NewDetails(a, name, target.Path(), contentInspection, true).Update("Loading read-only snapshot..."), target: target}
	if timeline {
		d.activeTab = timelineTab
	}
	if name == tlsCommand && target.GVR.R() == "secrets" {
		d.secretPath = target.Path()
	}
	connection, err := pinInspectionConnection(a.Conn())
	if err != nil {
		a.Flash().Err(err)
		return
	}
	d.connection = connection
	d.snapshotLoader = func(ctx context.Context, target SelectedResourceTarget) (inspectionSnapshot, error) {
		return loadTargetInspectionSnapshot(ctx, connection, target, name)
	}
	d.related = func(ctx context.Context, target SelectedResourceTarget) ([]inspectionReference, error) {
		return loadTargetInspectionReferences(ctx, connection, target, name)
	}
	if err := a.inject(d, false); err != nil {
		a.Flash().Err(err)
		return
	}
	d.refresh()
}

func (d *inspectionDetails) Init(ctx context.Context) error {
	d.contextName = d.app.Config.ActiveContextName()
	if err := d.Details.Init(ctx); err != nil {
		return err
	}
	d.cmdBuff.RemoveListener(d.Details)
	d.cmdBuff.AddListener(d)
	d.app.Styles.RemoveListener(d.Details)
	d.app.Styles.AddListener(d)
	if d.CompactWorkspace() {
		d.initInvestigationTabs()
	}
	d.actions.Add(ui.KeyR, ui.NewKeyAction("Refresh snapshot", func(*tcell.EventKey) *tcell.EventKey { d.refresh(); return nil }, true))
	d.actions.Add(ui.KeyM, ui.NewKeyAction("Toggle full messages", func(*tcell.EventKey) *tcell.EventKey {
		if d.snapshot.Investigation != nil && d.activeTab != investigationEvidenceTab {
			d.selectInvestigationTab(investigationEvidenceTab)
			return nil
		}
		d.messagesCompact = !d.messagesCompact
		d.renderSnapshotText(d.displayEvidence)
		return nil
	}, true))
	if d.related != nil {
		d.actions.Add(ui.KeyG, ui.NewKeyAction("Related resources", func(*tcell.EventKey) *tcell.EventKey { d.openRelated(); return nil }, true))
	}
	if d.title == tlsCommand {
		d.actions.Add(ui.KeyP, ui.NewKeyAction("Probe TLS endpoint", func(*tcell.EventKey) *tcell.EventKey { d.tlsForm(true); return nil }, true))
		if d.secretPath != "" {
			d.actions.Add(ui.KeyV, ui.NewKeyAction("Verify certificate trust", func(*tcell.EventKey) *tcell.EventKey { d.tlsForm(false); return nil }, true))
		}
	}
	return nil
}
func (d *inspectionDetails) Start() {
	d.cmdBuff.AddListener(d)
	d.restoreNavigationNamespace()
	d.app.Styles.RemoveListener(d.Details)
	d.app.Styles.RemoveListener(d)
	d.app.Styles.AddListener(d)
	d.StylesChanged(d.app.Styles)
	d.app.Prompt().SetModel(d.cmdBuff)
	if d.snapshot.Text != "" {
		d.app.Flash().Infof("Retained snapshot from %s; r makes a new observation", d.snapshot.CapturedAt.UTC().Format(time.RFC3339))
	}
}

// Investigation search commits when the prompt accepts its draft. Debounced
// completion may arrive after Enter or while a related view owns the screen.
func (d *inspectionDetails) BufferCompleted(text, suggestion string) {
	// Preserve synchronous fixture setup; running viewers commit in BufferActive.
	if !d.app.IsRunning() {
		d.Details.BufferCompleted(text, suggestion)
	}
}

func (d *inspectionDetails) BufferActive(state bool, kind model.BufferKind) {
	if !state && kind == model.FilterBuffer {
		text := d.cmdBuff.GetText()
		if !d.validSearch(text) {
			return
		}
		d.applyBufferCompleted(text)
	}
	d.Details.BufferActive(state, kind)
}

// StylesChanged recolors retained evidence without resetting its accepted search
// or scroll position. The inspector owns this listener, rather than Details.
func (d *inspectionDetails) StylesChanged(s *config.Styles) {
	d.applyStyles(s)
	text := d.displayEvidence
	if text == "" {
		text = strings.Join(d.model.Peek(), "\n")
	}
	d.renderSnapshotText(text)
}

func (d *inspectionDetails) restoreNavigationNamespace() {
	if d.returnDestination == nil {
		return
	}
	destination := d.returnDestination
	d.returnDestination = nil
	if d.app.Content.Top() != d || d.contextName != d.app.Config.ActiveContextName() ||
		d.app.Config.ActiveNamespace() != destination.destinationNamespace ||
		d.app.Config.DestinationRevision() != destination.revision {
		return
	}
	if err := d.app.switchNS(destination.sourceNamespace); err != nil {
		d.app.Flash().Err(err)
		return
	}
	// This still-owned nested return may renew only the exact ancestor tickets
	// that owned its source before the nested jump. User changes never renew them.
	for _, ownership := range destination.ancestors {
		ancestor := ownership.inspector
		if ancestor.contextName == d.contextName && ancestor.returnDestination == ownership.destination &&
			ownership.destination.revision == ownership.revision &&
			ownership.destination.destinationNamespace == destination.sourceNamespace {
			ownership.destination.revision = d.app.Config.DestinationRevision()
		}
	}
}

func (d *inspectionDetails) refresh() {
	if d.contextName != d.app.Config.ActiveContextName() {
		d.app.Flash().Warn("Context changed; reopen inspection")
		return
	}
	if d.cancel != nil {
		d.cancel()
	}
	d.generation++
	generation := d.generation
	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	d.cancel = cancel
	d.app.Flash().Info("Loading inspection snapshot...")
	target := d.target
	go func() {
		defer cancel()
		var snapshot inspectionSnapshot
		var err error
		if d.snapshotLoader != nil {
			snapshot, err = d.snapshotLoader(ctx, target)
		} else {
			snapshot.Text, err = d.loader(ctx)
			snapshot.CapturedAt = time.Now()
		}
		if ctx.Err() != nil {
			err = ctx.Err()
		}
		d.app.QueueUpdateDraw(func() {
			if d.app.Content.Top() == d && d.generation == generation && d.contextName == d.app.Config.ActiveContextName() {
				d.acceptSnapshot(snapshot, err)
			}
		})
	}()
}

func (d *inspectionDetails) acceptSnapshot(snapshot inspectionSnapshot, err error) {
	text := snapshot.Text
	if err != nil {
		d.refreshFailure = err.Error()
		text = "Inspection unavailable: " + err.Error()
		if d.snapshot.Text != "" {
			text += "\n\nRETAINED SNAPSHOT (refresh failed; evidence below was not replaced)\n" + d.snapshot.Text
		}
	} else {
		d.refreshFailure = ""
		d.snapshot = snapshot
		if snapshot.UID != "" {
			d.target.UID = snapshot.UID
		}
	}
	d.displayEvidence = text
	d.renderSnapshotText(text)
	if d.app != nil && d.app.IsRunning() {
		if err != nil {
			if d.snapshot.Text != "" {
				d.app.Flash().Warn("Refresh failed; retained evidence stays available")
			} else {
				d.app.Flash().Warn("Inspection unavailable; no snapshot retained")
			}
		} else {
			d.app.Flash().Info("Snapshot retained · r refreshes the observation")
		}
	}
}

func (d *inspectionDetails) renderSnapshotText(text string) {
	if d.snapshot.Investigation != nil && d.CompactWorkspace() {
		d.renderInvestigationChrome()
		if d.activeTab != investigationEvidenceTab {
			text = d.investigationTabText()
		}
	}
	if d.messagesCompact {
		text = compactInspectionMessages(text)
	}
	query, region := d.inspectionQuery, d.currentRegion
	row, col := d.text.GetScrollOffset()
	d.Update(text)
	if query != "" {
		d.preserveSearchScroll = true
		d.model.Filter(query)
		d.preserveSearchScroll = false
		if region < d.maxRegions {
			d.currentRegion = region
			d.text.Highlight(fmt.Sprintf("search_%d", region))
		}
	}
	d.text.ScrollTo(row, col)
	d.updateTitle()
}

//nolint:gocritic // Loading receives the captured immutable identity value.
func loadTargetInspection(ctx context.Context, conn client.Connection, target SelectedResourceTarget, name string) (string, error) {
	snapshot, err := loadTargetInspectionSnapshot(ctx, conn, target, name)
	return snapshot.Text, err
}

//nolint:gocritic // A snapshot read owns the captured immutable identity value.
func loadTargetInspectionSnapshot(ctx context.Context, conn client.Connection, target SelectedResourceTarget, name string) (inspectionSnapshot, error) {
	if err := target.Err(); err != nil {
		return inspectionSnapshot{}, err
	}
	dyn, err := conn.DynDial()
	if err != nil {
		return inspectionSnapshot{}, err
	}
	obj, err := dyn.Resource(target.GVR.GVR()).Namespace(target.Namespace).Get(ctx, target.Name, metav1.GetOptions{})
	if err != nil {
		return inspectionSnapshot{}, err
	}
	if err := verifySelectedIdentity(target, obj); err != nil {
		return inspectionSnapshot{}, err
	}
	snapshot := inspectionSnapshot{UID: obj.GetUID(), CapturedAt: time.Now()}
	identity := ""
	if target.UID == "" {
		identity = "\nSelected UID: unknown; continuity with the selected row cannot be verified.\n"
	}
	if name == tlsCommand {
		text, err := tlsResourceReport(ctx, conn, obj)
		snapshot.Text = text + identity
		return snapshot, err
	}
	snapshot.Text = resourceSummaryAt(obj, snapshot.CapturedAt) + identity
	snapshot.Investigation = inspect.NewInvestigation(obj, target.Context, target.GVR.String(), snapshot.CapturedAt)
	if target.UID == "" {
		snapshot.Investigation.Coverage = append(snapshot.Investigation.Coverage, inspect.InvestigationCoverage{
			Source: "selection identity", State: inspect.ObservationUnknown,
			Detail: "Selected row UID unavailable; continuity cannot be verified",
		})
	}
	pods, notice := workloadPods(ctx, conn, obj)
	if len(pods) > 100 {
		pods = pods[:100]
		notice = "Pod results truncated at 100; narrow the workload scope"
	}
	snapshot.Text += investigationWorkloadText(pods, notice)
	for _, pod := range pods {
		snapshot.Investigation.AddPod(pod)
	}
	if len(pods) > 0 || notice != "" {
		state := inspect.ObservationComplete
		if notice != "" {
			state = inspect.ObservationIncomplete
		}
		snapshot.Investigation.Coverage = append(snapshot.Investigation.Coverage, inspect.InvestigationCoverage{
			Source: "selector-matching Pods", State: state, Detail: notice + "; matching is not an ownership assertion",
		})
	}
	eventText, eventRecords, eventCoverage := resourceEventSnapshot(ctx, conn, obj)
	snapshot.Text += eventText
	snapshot.Investigation.AddEvents(eventRecords)
	snapshot.Investigation.Coverage = append(snapshot.Investigation.Coverage, eventCoverage)
	snapshot.Text += resourceOwners(obj)
	return snapshot, nil
}

func resourceEventSnapshot(ctx context.Context, conn client.Connection, obj *unstructured.Unstructured) (string, []corev1.Event, inspect.InvestigationCoverage) {
	coverage := inspect.InvestigationCoverage{Source: "events", State: inspect.ObservationUnknown, Detail: "UID-scoped retained events; not a complete history"}
	if obj.GetUID() == "" {
		coverage.Detail = "Object UID missing"
		return "\nEvents unavailable: object UID missing\n", nil, coverage
	}
	k, err := conn.Dial()
	if err != nil {
		coverage.Detail = err.Error()
		if apierrors.IsForbidden(err) || apierrors.IsUnauthorized(err) {
			coverage.State = inspect.ObservationDenied
		}
		return "\nEvents unavailable: " + err.Error() + "\n", nil, coverage
	}
	events, err := k.CoreV1().Events(obj.GetNamespace()).List(ctx, metav1.ListOptions{
		FieldSelector: fields.OneTermEqualSelector("involvedObject.uid", string(obj.GetUID())).String(), Limit: 100,
	})
	if err != nil {
		coverage.Detail = err.Error()
		if apierrors.IsForbidden(err) || apierrors.IsUnauthorized(err) {
			coverage.State = inspect.ObservationDenied
		}
		return "\nEvents unavailable: " + err.Error() + "\n", nil, coverage
	}
	sort.SliceStable(events.Items, func(i, j int) bool { return eventTime(&events.Items[i]).After(eventTime(&events.Items[j])) })
	text := "\nEVENTS (UID-scoped API snapshot; latest first, not a complete history)\n"
	count := 0
	for i := range events.Items[:min(100, len(events.Items))] {
		e := &events.Items[i]
		if e.InvolvedObject.UID != obj.GetUID() {
			continue
		}
		count++
		text += fmt.Sprintf("%s  %s  %s  count=%d\n", eventTime(e).UTC().Format(time.RFC3339), e.Type, e.Reason, e.Count)
		text += inspectionMessage(e.Message)
	}
	if count == 0 {
		text += "No retained events reported. This does not establish health.\n"
	}
	if events.Continue != "" || len(events.Items) > 100 {
		text += "Event results truncated at 100; use the Events view for more.\n"
		coverage.State = inspect.ObservationIncomplete
		coverage.Detail = "Results truncated at 100; retained events are not a complete history"
	} else {
		coverage.State = inspect.ObservationComplete
	}
	return text, events.Items, coverage
}

func resourceSummary(o *unstructured.Unstructured) string {
	return resourceSummaryAt(o, time.Now())
}

func resourceSummaryAt(o *unstructured.Unstructured, captured time.Time) string {
	var b strings.Builder
	uid := string(o.GetUID())
	if uid == "" {
		uid = workspaceUnknown
	}
	fmt.Fprintf(&b, "READ-ONLY SNAPSHOT\n%s %s\nUID: %s\nCaptured: %s\nSource: Kubernetes API; bounded observation, not a health verdict\n",
		o.GetKind(), client.FQN(o.GetNamespace(), o.GetName()), uid, captured.UTC().Format(time.RFC3339))
	b.WriteString(resourceStatus(o))
	b.WriteString("\nCONDITIONS\n")
	conditions, _, _ := unstructured.NestedSlice(o.Object, "status", "conditions")
	sort.SliceStable(conditions, func(i, j int) bool { return conditionPriority(conditions[i]) < conditionPriority(conditions[j]) })
	for _, c := range conditions {
		if m, ok := c.(map[string]any); ok {
			fmt.Fprintf(&b, "%v: %v", m["type"], m["status"])
			if reason, ok := m["reason"].(string); ok && reason != "" {
				fmt.Fprintf(&b, " | %s", reason)
			}
			b.WriteString("\n")
			if message, ok := m["message"].(string); ok && message != "" {
				b.WriteString(inspectionMessage(message))
			}
		}
	}
	if len(conditions) == 0 {
		b.WriteString("No conditions reported; absence is not proof of health.\n")
	}
	b.WriteString("\nCONTAINERS (selected resource only)\n")
	for _, field := range []string{"initContainerStatuses", "containerStatuses", "ephemeralContainerStatuses"} {
		containers, _, _ := unstructured.NestedSlice(o.Object, "status", field)
		for _, c := range containers {
			if m, ok := c.(map[string]any); ok {
				fmt.Fprintf(&b, "%v: %s | restarts: %v\n", m["name"], containerReadiness(m["ready"]), m["restartCount"])
				for _, state := range []string{"state", "lastState"} {
					for _, phase := range []string{"waiting", "running", "terminated"} {
						s, found, _ := unstructured.NestedMap(m, state, phase)
						if found {
							fmt.Fprintf(&b, "  %s: %s", state, phase)
							for _, key := range []string{"reason", "exitCode", "startedAt", "finishedAt"} {
								if value, ok := s[key]; ok {
									fmt.Fprintf(&b, " %s=%v", key, value)
								}
							}
							b.WriteString("\n")
							if message, ok := s["message"].(string); ok && message != "" {
								b.WriteString(inspectionMessage(message))
							}
						}
					}
				}
			}
		}
	}
	return b.String()
}

func inspectionMessage(message string) string {
	lines := strings.Split(message, "\n")
	if len(lines) == 0 || message == "" {
		return ""
	}
	text := "  Message: " + lines[0] + "\n"
	for _, line := range lines[1:] {
		text += "    Message continuation: " + line + "\n"
	}
	return text
}

func compactInspectionMessages(text string) string {
	lines := strings.Split(text, "\n")
	result := make([]string, 0, len(lines))
	for _, line := range lines {
		if strings.HasPrefix(line, "    Message continuation: ") {
			continue
		}
		if strings.HasPrefix(line, "  Message: ") {
			runes := []rune(line)
			if len(runes) > 120 {
				line = string(runes[:120]) + "…"
			}
			line += " (m expands full messages)"
		}
		result = append(result, line)
	}
	return strings.Join(result, "\n")
}

func conditionPriority(raw any) int {
	condition, ok := raw.(map[string]any)
	if !ok {
		return 3
	}
	if condition["status"] == "Unknown" || condition["status"] == "False" {
		return 0
	}
	if condition["status"] == "True" && (condition["type"] == "Failed" || condition["type"] == "Degraded") {
		return 0
	}
	return 1
}

func containerReadiness(value any) string {
	ready, reported := value.(bool)
	if !reported {
		return "Readiness unknown"
	}
	if ready {
		return "Ready"
	}
	return "Not ready"
}

func resourceOwners(o *unstructured.Unstructured) string {
	var b strings.Builder
	b.WriteString("\nOWNERS\n")
	for _, r := range o.GetOwnerReferences() {
		fmt.Fprintf(&b, "%s %s (%s)\n", r.Kind, r.Name, r.APIVersion)
	}
	if len(o.GetOwnerReferences()) == 0 {
		b.WriteString("No owner references reported.\n")
	}
	return b.String()
}

func resourceStatus(o *unstructured.Unstructured) string {
	var b strings.Builder
	b.WriteString("\nSTATUS / REASON\n")
	for _, field := range []string{"phase", "reason", "message"} {
		if value := nestedText(o.Object, "status", field); value != "" {
			fmt.Fprintf(&b, "%s: %s\n", field, value)
		}
	}
	for _, field := range []string{"initContainerStatuses", "containerStatuses", "ephemeralContainerStatuses"} {
		statuses, _, _ := unstructured.NestedSlice(o.Object, "status", field)
		for _, row := range statuses {
			status, ok := row.(map[string]any)
			if !ok {
				continue
			}
			for _, state := range []string{"state", "lastState"} {
				for _, phase := range []string{"waiting", "terminated"} {
					if reason := nestedText(status, state, phase, "reason"); reason != "" {
						fmt.Fprintf(&b, "Container %v | %s %s: %s | restarts: %v\n", status["name"], state, phase, reason, status["restartCount"])
					}
				}
			}
		}
	}
	if b.String() == "\nSTATUS / REASON\n" {
		b.WriteString("No phase or failure reason reported; inspect the conditions and evidence below.\n")
	}
	return b.String()
}

func inspectionMarkup(a *App, text string) string {
	lines := strings.Split(text, "\n")
	for i, line := range lines {
		switch {
		case line == "USAGE / REQUESTS" || line == "Next evidence checks" ||
			strings.HasPrefix(line, "INCIDENT TIMELINE") || strings.HasPrefix(line, "UTC  ") || line == "TIME UNKNOWN":
			lines[i] = detailStyled(a.Styles.Semantic().Focus.String(), "b", line)
		case strings.HasPrefix(line, "[!] "):
			lines[i] = detailStyled(a.Styles.Semantic().Failure.String(), "b", line)
		case strings.HasPrefix(line, "[~] "):
			lines[i] = detailStyled(a.Styles.Semantic().Warning.String(), "", line)
		case strings.HasPrefix(line, "[?] "):
			lines[i] = detailStyled(a.Styles.Semantic().Unknown.String(), "", line)
		case line == "CURRENT FINDINGS" || strings.HasPrefix(line, "CONTAINER STATUS") || line == "VISIBILITY" || line == "NEXT CHECKS" ||
			line == "RETAINED EVENTS" || strings.HasPrefix(line, "RESOURCE BUDGETS") || strings.HasPrefix(line, "CURRENT CONTAINERS") ||
			strings.HasPrefix(line, "RESOURCE COMPARISON") || strings.HasPrefix(line, "OBSERVATIONS ·") || line == "LIMITATIONS":
			lines[i] = detailStyled(a.Styles.Semantic().Focus.String(), "b", line)
		case line == "TRUST SOURCE" || line == "VERIFIED TLS HANDSHAKE" || line == "TLS CONFIGURATION REFERENCES" || strings.HasPrefix(line, "WORKLOAD PODS (") ||
			line == "OWNERS" || line == "CONDITIONS" || line == "STATUS / REASON" || line == "READ-ONLY SNAPSHOT" ||
			strings.HasPrefix(line, "CONTAINERS (") || strings.HasPrefix(line, "EVENTS (") || strings.HasPrefix(line, "CERTIFICATE "):
			lines[i] = detailStyled(a.Styles.Views().Yaml.KeyColor.String(), "b", line)
		case line == "EXPIRED" || line == "NOT YET VALID" || line == "VERIFICATION FAILED":
			lines[i] = detailStyled(a.Styles.K9s.Frame.Status.ErrorColor.String(), "b", line)
		default:
			lines[i] = wbText(line)
		}
	}
	return strings.Join(lines, "\n")
}

func eventTime(e *corev1.Event) time.Time {
	if e.Series != nil && !e.Series.LastObservedTime.IsZero() {
		return e.Series.LastObservedTime.Time
	}
	if !e.LastTimestamp.IsZero() {
		return e.LastTimestamp.Time
	}
	if !e.EventTime.IsZero() {
		return e.EventTime.Time
	}
	return e.CreationTimestamp.Time
}
