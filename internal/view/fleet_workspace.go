// SPDX-License-Identifier: Apache-2.0
// Modified for k9+; see NOTICE.
package view

import (
	"context"
	"fmt"
	"strings"

	"github.com/derailed/k9s/internal/client"
	"github.com/derailed/k9s/internal/config"
	"github.com/derailed/k9s/internal/fleet"
	"github.com/derailed/k9s/internal/inspect"
	"github.com/derailed/k9s/internal/ui"
	"github.com/derailed/tcell/v2"
	"github.com/derailed/tview"
	"github.com/mattn/go-runewidth"
	corev1 "k8s.io/api/core/v1"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
	"k8s.io/client-go/dynamic"
	typedcorev1 "k8s.io/client-go/kubernetes/typed/core/v1"
)

const fleetCommandToken = "fleet"

type fleetWorkspace struct {
	*Details
	target                          SelectedResourceTarget
	scope                           fleet.Scope
	snapshot                        *fleet.Snapshot
	loader                          func(context.Context, fleet.Scope) (*fleet.Snapshot, error)
	cancel                          context.CancelFunc
	generation, destinationRevision uint64
	active, loading                 bool
	failure                         string
	header, footer                  *tview.TextView
	width, height                   int
	differencesOnly                 bool
	comparison                      fleetComparison
}

func (c *Command) fleetCommand(line string) {
	fields := strings.Fields(line)
	if len(fields) != 2 && len(fields) != 5 {
		c.app.Flash().Warn("Use :fleet peer-context [deployments|statefulsets|daemonsets|jobs namespace name]")
		return
	}
	var target SelectedResourceTarget
	if len(fields) == 2 {
		owner, ok := c.app.Content.Top().(actionOwner)
		if !ok {
			c.app.Flash().Warn("Select a native workload first")
			return
		}
		target = actionTarget(owner, c.app.Config.ActiveContextName())
		if target.UID == "" {
			c.app.Flash().Warn("Resource UID unavailable; refresh the source list")
			return
		}
	} else {
		kinds := map[string]*client.GVR{"deployments": client.DpGVR, "statefulsets": client.StsGVR, "daemonsets": client.DsGVR, "jobs": client.JobGVR}
		target = SelectedResourceTarget{Context: c.app.Config.ActiveContextName(), GVR: kinds[fields[2]], Namespace: fields[3], Name: fields[4]}
	}
	if err := target.Err(); err != nil {
		c.app.Flash().Warn(err.Error())
		return
	}
	scope := fleet.Scope{Contexts: [2]string{target.Context, fields[1]}, GVR: target.GVR.GVR(), Namespace: target.Namespace, Name: target.Name, PrimaryUID: target.UID}
	if err := scope.Validate(); err != nil {
		c.app.Flash().Warn(err.Error())
		return
	}
	conn := c.app.Conn()
	if conn == nil || conn.Config() == nil {
		c.app.Flash().Warn("Context configuration unavailable")
		return
	}
	factory := fleetActorFactory(conn.Config(), &scope)
	v := &fleetWorkspace{Details: NewDetails(c.app, "Fleet facts", target.Path(), contentInspection, true),
		target: target, scope: scope, destinationRevision: c.app.Config.DestinationRevision()}
	v.loader = func(ctx context.Context, scope fleet.Scope) (*fleet.Snapshot, error) {
		return fleet.Collect(ctx, scope, factory)
	}
	if err := c.app.inject(v, false); err != nil {
		c.app.Flash().Err(err)
	}
}

// fleetActorFactory captures both actor configurations without global switching.
func fleetActorFactory(cfg *client.Config, scope *fleet.Scope) fleet.Factory {
	// Capture both configurations on the UI thread, without contacting either API.
	snapshots := [2]*client.Config{cfg.Snapshot(scope.Contexts[0]), cfg.Snapshot(scope.Contexts[1])}
	return func(ctx context.Context, name string) (fleet.Actor, error) {
		index := 0
		if name == scope.Contexts[1] {
			index = 1
		}
		restConfig, err := snapshots[index].RESTConfig()
		if err != nil {
			return fleet.Actor{}, err
		}
		if cancelErr := ctx.Err(); cancelErr != nil {
			return fleet.Actor{}, cancelErr
		}
		restConfig.Timeout = fleet.ReadTimeout
		reader, err := dynamic.NewForConfig(restConfig)
		if err != nil {
			return fleet.Actor{}, err
		}
		core, err := typedcorev1.NewForConfig(restConfig)
		if err != nil {
			return fleet.Actor{}, err
		}
		return fleet.Actor{Reader: reader, Authority: restConfig.Host, NamespaceGet: func(ctx context.Context, name string) (*corev1.Namespace, error) {
			return core.Namespaces().Get(ctx, name, metav1.GetOptions{})
		}}, nil
	}
}

func (*fleetWorkspace) CompactWorkspace() bool                     { return true }
func (v *fleetWorkspace) SelectedResource() SelectedResourceTarget { return v.target }
func (v *fleetWorkspace) Init(ctx context.Context) error {
	if err := v.Details.Init(ctx); err != nil {
		return err
	}
	v.SetBorder(false).SetBorderPadding(0, 0, 0, 0)
	v.app.Styles.RemoveListener(v.Details)
	v.app.Styles.AddListener(v)
	v.header = tview.NewTextView().SetWrap(false).SetDynamicColors(true)
	v.footer = tview.NewTextView().SetWrap(false).SetDynamicColors(true)
	v.Flex.Clear().SetDirection(tview.FlexRow).AddItem(v.header, 3, 0, false).AddItem(v.text, 0, 1, true).AddItem(v.footer, 1, 0, false)
	v.actions.Add(ui.KeyR, ui.NewKeyAction("Refresh two-context facts", func(event *tcell.EventKey) *tcell.EventKey {
		if v.cmdBuff.IsActive() {
			return event
		}
		v.refresh()
		return nil
	}, true))
	v.actions.Add(ui.KeyD, ui.NewKeyAction("Show differences and unknowns", func(event *tcell.EventKey) *tcell.EventKey {
		if v.cmdBuff.IsActive() {
			return event
		}
		v.differencesOnly = !v.differencesOnly
		v.render()
		v.text.ScrollToBeginning()
		return nil
	}, true))
	v.render()
	return nil
}
func (v *fleetWorkspace) Start() {
	v.active = true
	v.app.Prompt().SetModel(v.cmdBuff)
	v.app.Styles.RemoveListener(v.Details)
	v.app.Styles.RemoveListener(v)
	v.app.Styles.AddListener(v)
	v.StylesChanged(v.app.Styles)
	if v.snapshot == nil && !v.loading && v.loader != nil {
		v.refresh()
	}
}
func (v *fleetWorkspace) Stop() {
	v.active, v.loading = false, false
	v.generation++
	if v.cancel != nil {
		v.cancel()
		v.cancel = nil
	}
	v.app.Styles.RemoveListener(v)
	v.Details.Stop()
}
func (v *fleetWorkspace) StylesChanged(styles *config.Styles) { v.applyStyles(styles); v.render() }
func (v *fleetWorkspace) Draw(screen tcell.Screen) {
	if ui.DrawTaskSizeNotice(screen, v.Flex.Box) {
		return
	}
	_, _, width, height := v.GetInnerRect()
	if width != v.width || height != v.height {
		v.width, v.height = width, height
		v.render()
	}
	v.chrome()
	v.Flex.Draw(screen)
}
func (v *fleetWorkspace) destinationCurrent() bool {
	return v.target.Context == v.app.Config.ActiveContextName() && v.destinationRevision == v.app.Config.DestinationRevision()
}
func (v *fleetWorkspace) refresh() {
	if !v.destinationCurrent() {
		v.failure = "Destination changed; reopen fleet facts"
		v.render()
		return
	}
	if v.loader == nil {
		return
	}
	if v.cancel != nil {
		v.cancel()
	}
	v.generation++
	generation, scope := v.generation, v.scope
	ctx, cancel := context.WithTimeout(v.app.sessionContext(), fleet.CollectionTimeout)
	v.cancel, v.loading = cancel, true
	v.chrome()
	go func() {
		defer cancel()
		snapshot, err := v.loader(ctx, scope)
		if ctx.Err() == context.Canceled || !v.app.IsRunning() {
			return
		}
		v.app.QueueUpdateDraw(func() {
			if v.accepts(generation) {
				v.accept(snapshot, err)
			}
		})
	}()
}
func (v *fleetWorkspace) accepts(generation uint64) bool {
	return v.active && generation == v.generation && v.destinationCurrent() && v.app.Content.Top() == v
}
func (v *fleetWorkspace) accept(snapshot *fleet.Snapshot, err error) {
	v.loading = false
	if err != nil {
		v.failure = "Collection unavailable; prior facts retained"
	} else if snapshot == nil {
		v.failure = "No observations returned"
	} else {
		v.failure = ""
		if v.snapshot != nil {
			for i := range snapshot.Observations {
				fresh, prior := snapshot.Observations[i], v.snapshot.Observations[i]
				if len(fresh.Facts) == 0 && len(prior.Facts) > 0 && transientFleetFailure(fresh.State) {
					prior.State = "Retained; refresh " + fresh.State
					snapshot.Observations[i] = prior
				}
			}
		}
		v.snapshot = snapshot
		v.comparison = compareFleetFacts(snapshot)
		if v.scope.PrimaryUID == "" && len(snapshot.Observations[0].Facts) > 0 {
			v.scope.PrimaryUID = snapshot.Observations[0].UID
			v.target.UID = v.scope.PrimaryUID
		}
	}
	v.render()
}

func transientFleetFailure(state string) bool {
	switch state {
	case inspect.ObservationDenied, "authentication unavailable", "timeout", "canceled", "actor unavailable":
		return true
	default:
		return strings.HasPrefix(state, "read/setup unavailable")
	}
}

func (v *fleetWorkspace) chrome() {
	if v.header == nil {
		return
	}
	width := v.width
	if width <= 0 {
		width = 80
	}
	p := v.app.Styles.Semantic()
	state, accent := "Read only | named GETs | pending", p.Progress
	if v.snapshot != nil {
		state, accent = v.comparison.summary(width), p.Text
		if width >= 80 && !v.snapshot.CapturedAt.IsZero() {
			state += "   " + v.snapshot.CapturedAt.UTC().Format("15:04:05Z")
		}
		if v.snapshot.MayAlias() {
			state, accent = "Same API and namespace UID. These contexts may alias one cluster.", p.Warning
		}
	}
	if v.loading {
		state, accent = "Refreshing two named workloads", p.Progress
	}
	if v.failure != "" {
		state, accent = v.failure, p.Warning
	}
	if !v.destinationCurrent() {
		state, accent = retainedDestinationChanged, p.Warning
	}
	title := "Fleet facts / " + v.target.Path()
	if width >= 80 {
		title += "   " + v.scope.GVR.Resource
	}
	left, right := orNA(v.scope.Contexts[0]), orNA(v.scope.Contexts[1])
	limit := (width - 17) / 2
	names := "A  " + ui.Truncate(left, limit) + "     B  " + ui.Truncate(right, limit)
	v.header.SetText(strings.Join([]string{
		workspaceHeading(ui.Truncate(title, width), p.Focus, p.Panel),
		workspaceHeading(names, p.Category, p.Panel),
		workspaceHeading(ui.Truncate(state, width), accent, p.Panel),
	}, "\n"))
	mode := "d differences + unknowns"
	if v.differencesOnly {
		mode = "d all fields"
	}
	hints := mode + "   r refresh   / search   Esc back"
	if width < len(hints) {
		mode = "d diff"
		if v.differencesOnly {
			mode = "d all"
		}
		hints = mode + "  r refresh  / search  Esc back"
	}
	v.footer.SetText(workspaceHeading(hints, p.Focus, p.Panel))
	for _, item := range []*tview.TextView{v.header, v.footer} {
		item.SetBackgroundColor(p.Panel.Color())
		item.SetTextColor(config.ReadableForeground(p.Text.Color(), p.Panel.Color()))
	}
}

func (v *fleetWorkspace) render() {
	if v.header == nil {
		return
	}
	v.chrome()
	body := "Loading two explicit named reads..."
	if v.snapshot != nil {
		body = v.comparison.text(v.snapshot, v.width, v.differencesOnly)
	} else if v.failure != "" {
		body = v.failure
	}
	row, col := v.text.GetScrollOffset()
	query := v.inspectionQuery
	v.Update(body)
	if query != "" {
		v.model.Filter(query)
	}
	v.text.ScrollTo(row, col)
}

// Pair by API field, never by row position. Reordered containers, missing
// conditions and independent read failures must not shift unrelated values.
type fleetPair struct {
	category, name string
	values         [2][]string
}
type fleetComparison struct {
	rows                   []fleetPair
	equal, differ, unknown int
	retained               bool
}

const (
	fleetUnpaired  = "[?] "
	fleetDifferent = "[~] "
	fleetEqual     = "[=] "
)

func (row *fleetPair) marker() string {
	a, b := row.values[0], row.values[1]
	if len(a) != 1 || len(b) != 1 || a[0] == "" || b[0] == "" || a[0] == workspaceUnknown || b[0] == workspaceUnknown {
		return fleetUnpaired
	}
	if a[0] != b[0] {
		return fleetDifferent
	}
	return fleetEqual
}

func compareFleetFacts(s *fleet.Snapshot) fleetComparison {
	var comparison fleetComparison
	indexes := make(map[[2]string]int)
	for i := range s.Observations {
		o := &s.Observations[i]
		if strings.HasPrefix(o.State, "Retained;") {
			comparison.retained = true
		}
		for _, f := range o.Facts {
			key := [2]string{f.Category, f.Name}
			index, ok := indexes[key]
			if !ok {
				index = len(comparison.rows)
				indexes[key] = index
				comparison.rows = append(comparison.rows, fleetPair{category: f.Category, name: f.Name})
			}
			row := &comparison.rows[index]
			row.values[i] = append(row.values[i], f.Value)
		}
	}
	for i := range comparison.rows {
		switch comparison.rows[i].marker() {
		case fleetUnpaired:
			comparison.unknown++
		case fleetDifferent:
			comparison.differ++
		default:
			comparison.equal++
		}
	}
	return comparison
}

func (c *fleetComparison) summary(width int) string {
	if len(c.rows) == 0 {
		return "No comparable fields. Check both reads."
	}
	prefix := ""
	if c.retained {
		prefix = "Retained data   "
	}
	if width < 80 {
		return fmt.Sprintf("%s~ %d   = %d   ? %d", prefix, c.differ, c.equal, c.unknown)
	}
	return fmt.Sprintf("%s[~] %d different   [=] %d equal   [?] %d unknown", prefix, c.differ, c.equal, c.unknown)
}

func (c *fleetComparison) text(snapshot *fleet.Snapshot, width int, differencesOnly bool) string {
	var lines []string
	for i := range snapshot.Observations {
		o := &snapshot.Observations[i]
		lines = append(lines, fmt.Sprintf("%c  %s / %s  %s", 'A'+i, orNA(o.Context), orNA(o.State), fullAt(o.CapturedAt)))
	}
	if snapshot.MayAlias() {
		lines = append(lines, "[~] Same authority and Namespace UID; contexts may alias one cluster")
	}
	if differencesOnly {
		lines = append(lines, "Differences and unknowns only")
	}
	if c.unknown > 0 {
		lines = append(lines, "[?] Missing, repeated or unknown values cannot be compared.")
	}
	if len(c.rows) > 0 && (!differencesOnly || c.differ+c.unknown > 0) {
		if width >= 80 {
			lines = append(lines, fleetColumns("    ", "FIELD", "A   PRIMARY", "B   PEER", width)...)
		}
		for i := range c.rows {
			r := &c.rows[i]
			if differencesOnly && r.marker() == fleetEqual {
				continue
			}
			field := r.category + " / " + r.name
			lines = append(lines, fleetColumns(r.marker(), field, r.value(0), r.value(1), width)...)
		}
	} else if len(c.rows) > 0 {
		lines = append(lines, "No differences in the captured fields.")
	}
	lines = append(lines, "", "VISIBILITY")
	for i := range snapshot.Observations {
		o := &snapshot.Observations[i]
		nsUID := string(o.NamespaceUID)
		if nsUID == "" {
			nsUID = "unknown (optional exact GET)"
		}
		lines = append(lines, fmt.Sprintf("%c  %s   API %s", 'A'+i, orNA(o.Context), orNA(o.Authority)),
			"   Namespace "+orNA(o.Namespace)+"   Namespace UID "+nsUID,
			"   UID "+orNA(string(o.UID))+"   RV "+orNA(o.ResourceVersion))
	}
	lines = append(lines,
		"Scope: exact "+snapshot.Scope.GVR.String()+" / "+snapshot.Scope.Namespace+"/"+snapshot.Scope.Name,
		"LIMITATIONS",
		"Names do not establish the same application or cross-cluster identity.",
		"Template images are declarations; no runtime image adoption evidence.",
		"Facts do not prove compatibility or rollout health; missing status is unknown.")
	return strings.Join(lines, "\n")
}

func (row *fleetPair) value(i int) string {
	if len(row.values[i]) == 0 {
		return "Not observed"
	}
	return strings.Join(row.values[i], ", ")
}

// Keep long values intact for search and copy. A long digest can differ in the
// last characters only, so expand those rows instead of eliding their suffix.
func fleetColumns(mark, field, left, right string, width int) []string {
	labelWidth := min(42, (width-10)/2)
	valueWidth := (width - labelWidth - 10) / 2
	if width < 80 || runewidth.StringWidth(field) > labelWidth ||
		runewidth.StringWidth(left) > valueWidth || runewidth.StringWidth(right) > valueWidth {
		return []string{mark + field, "    A  " + left, "    B  " + right}
	}
	return []string{mark + runewidth.FillRight(field, labelWidth) + " | " + runewidth.FillRight(left, valueWidth) + " | " + right}
}
