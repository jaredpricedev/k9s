// SPDX-License-Identifier: Apache-2.0
// Modified for k9+; see NOTICE.
package view

import (
	"context"
	"encoding/base64"
	"fmt"
	"strings"
	"time"

	"github.com/derailed/k9s/internal/client"
	"github.com/derailed/k9s/internal/inspect"
	"github.com/derailed/k9s/internal/ui"
	"github.com/derailed/tcell/v2"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
	"k8s.io/apimachinery/pkg/apis/meta/v1/unstructured"
)

const glanceReady = "Ready"
const statusInitContainers = "initContainerStatuses"
const statusContainers = "containerStatuses"

type browserGlance struct {
	active               bool
	target               SelectedResourceTarget
	revision, generation uint64
	cancel               context.CancelFunc
	title                string
	lines                []string
	observed             time.Time
}

func (b *Browser) bindTools(actions *ui.KeyActions) {
	actions.Add(tcell.KeyF9, ui.NewKeyAction("Glance at events, Pods or TLS", b.toggleGlance, false))
	actions.Add(tcell.KeyF10, ui.NewKeyAction("Troubleshooting packs", func(e *tcell.EventKey) *tcell.EventKey {
		return b.app.showPicker(e, palettePacks)
	}, false))
	actions.Add(tcell.KeyF11, ui.NewKeyAction("Application dashboard", func(*tcell.EventKey) *tcell.EventKey {
		b.app.openAppBoard()
		return nil
	}, false))
}

func (b *Browser) toggleGlance(*tcell.EventKey) *tcell.EventKey {
	if b.glance.active {
		b.closeGlance()
		return nil
	}
	if b.InspectorAvailability() != "" {
		b.app.Flash().Info("Glance needs 42 columns and 12 content rows")
		return nil
	}
	b.glance.active = true
	b.SetGlance(b.glanceFrame)
	return nil
}

func (b *Browser) closeGlance() {
	if b.glance.cancel != nil {
		b.glance.cancel()
	}
	b.glance = browserGlance{generation: b.glance.generation + 1}
	b.SetGlance(nil)
}

// A draw reuses the last selection's summary. Keyboard autorepeat cancels
// the pending read, and a stopped browser cannot publish a late result.
func (b *Browser) glanceFrame() (title string, lines []string) {
	g := &b.glance
	target := b.SelectedResource()
	revision := b.app.Config.DestinationRevision()
	if sameGlanceTarget(&target, &g.target) && revision == g.revision && (g.cancel != nil || time.Since(g.observed) < 15*time.Second) {
		return g.title, g.lines
	}
	if g.cancel != nil {
		g.cancel()
	}
	*g = browserGlance{active: true, target: target, revision: revision, generation: g.generation + 1, title: "GLANCE  " + target.Path(), observed: time.Now()}
	if err := target.Err(); err != nil {
		g.lines = []string{err.Error()}
		return g.title, g.lines
	}
	if target.UID == "" {
		g.lines = []string{"Waiting for a verified resource identity. Ctrl-R refreshes the list."}
		return g.title, g.lines
	}
	// Browsing Secrets should never fetch a fresh copy of private data.
	if target.GVR.String() == client.SecGVR.String() {
		g.lines = []string{"Certificate data not cached. Use :tls for an explicit read."}
		if b.app.factory != nil {
			raw, err := b.app.factory.CachedGet(target.GVR, b.GetNamespace(), target.Path())
			if o, ok := raw.(*unstructured.Unstructured); err == nil && ok && o != nil && verifySelectedIdentity(target, o) == nil {
				g.lines = glanceTLS(o, time.Now())
				g.title = "SECRET  ·  " + target.Path() + "  ·  cached"
			}
		}
		return g.title, g.lines
	}
	conn, err := pinInspectionConnection(b.app.Conn())
	if err != nil {
		g.lines = []string{"Connection unavailable. Open :connection for details."}
		return g.title, g.lines
	}
	g.lines = []string{"Reading this selection…"}
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	g.cancel = cancel
	go b.readGlance(ctx, cancel, conn, &target, revision, g.generation)
	return g.title, g.lines
}

func (b *Browser) readGlance(ctx context.Context, cancel context.CancelFunc, conn client.Connection, target *SelectedResourceTarget, revision, generation uint64) {
	defer cancel()
	select {
	case <-ctx.Done():
		return
	case <-time.After(180 * time.Millisecond):
	}
	title, lines := glanceSnapshot(ctx, conn, target)
	if ctx.Err() == context.Canceled || !b.app.IsRunning() {
		return
	}
	b.app.QueueUpdateDraw(func() {
		g := &b.glance
		current := b.SelectedResource()
		if !g.active || generation != g.generation || revision != b.app.Config.DestinationRevision() || !sameGlanceTarget(&current, target) {
			return
		}
		g.observed = time.Now()
		g.cancel = nil
		g.title = title + "  ·  " + target.Path() + "  ·  " + g.observed.Format("15:04:05")
		g.lines = lines
	})
}

func glanceSnapshot(ctx context.Context, conn client.Connection, t *SelectedResourceTarget) (title string, lines []string) {
	unavailable := []string{"Read unavailable. Check the selected object, connection and read permissions."}
	dyn, err := conn.DynDial()
	if err != nil || t.Err() != nil || t.UID == "" {
		return "GLANCE", unavailable
	}
	obj, err := dyn.Resource(t.GVR.GVR()).Namespace(t.Namespace).Get(ctx, t.Name, metav1.GetOptions{})
	if err != nil || verifySelectedIdentity(*t, obj) != nil {
		return "GLANCE", unavailable
	}

	if pods, notice := workloadPods(ctx, conn, obj); len(pods) > 0 || notice != "" {
		return "MATCHING PODS", glancePods(pods, notice)
	}
	_, events, coverage := resourceEventSnapshot(ctx, conn, obj)
	lines = []string{}
	for i := range events {
		e := &events[i]
		if e.InvolvedObject.UID != obj.GetUID() {
			continue
		}
		lines = append(lines, fmt.Sprintf("%s  %s  %s ×%d   %s", eventTime(e).UTC().Format("15:04Z"), e.Type, e.Reason, max(1, e.Count), e.Message))
		if len(lines) == 5 {
			break
		}
	}
	if len(lines) == 0 {
		lines = append(lines, "No matching events in this snapshot.")
	}
	if coverage.State != inspect.ObservationComplete {
		lines = append([]string{"Event coverage incomplete or unavailable."}, lines...)
	}
	if t.GVR.String() == client.PodGVR.String() {
		lines = append(containerSummary(obj), lines...)
		lines = append(lines, "l Logs  ·  F10 Packs  ·  :timeline Incident history")
	}
	return "RECENT EVENTS", lines
}

func glanceTLS(o *unstructured.Unstructured, now time.Time) []string {
	typ, _, _ := unstructured.NestedString(o.Object, "type")
	if typ != "kubernetes.io/tls" {
		return []string{"Non-TLS Secret. Values are hidden."}
	}
	raw, ok, _ := unstructured.NestedString(o.Object, "data", "tls.crt")
	if !ok || len(raw) > base64.StdEncoding.EncodedLen(1<<20) {
		return []string{"Certificate absent or over 1 MiB."}
	}
	pem, err := base64.StdEncoding.DecodeString(raw)
	if err != nil {
		return []string{"Certificate encoding invalid."}
	}
	report, err := inspect.Certificates(pem, now)
	if err != nil {
		return []string{"Could not parse the public certificate."}
	}
	lines := strings.Split(report, "\n")
	if len(lines) < 7 {
		return []string{"Certificate metadata unavailable."}
	}
	return []string{lines[1] + "   " + lines[5], lines[2], lines[3], lines[6], "First certificate   ·   :tls for full chain details"}
}

func glancePods(pods []*unstructured.Unstructured, notice string) []string {
	var issues, ready []string
	for _, pod := range pods {
		phase, _, _ := unstructured.NestedString(pod.Object, "status", "phase")
		conditions, _, _ := unstructured.NestedSlice(pod.Object, "status", "conditions")
		ok := false
		for _, value := range conditions {
			c, _ := value.(map[string]any)
			if c["type"] == glanceReady && c["status"] == "True" {
				ok = true
			}
		}
		if ok {
			ready = append(ready, "Ready    "+pod.GetName())
		} else {
			issues = append(issues, fmt.Sprintf("%-10s %s   ·   not confirmed ready", phase, pod.GetName()))
		}
	}
	lines := []string{fmt.Sprintf("%d/%d ready   ·   selector matches   ·   :rollout for controller details", len(ready), len(pods))}
	if notice != "" {
		if len(pods) == 0 {
			return []string{"No matching Pods visible. Check selector and list access."}
		}
		lines = append(lines, "Partial list. Narrow the workload scope.")
	}
	return append(lines, append(issues, ready...)...)
}

func sameResourceType(a, b *SelectedResourceTarget) bool {
	return a.GVR == b.GVR || (a.GVR != nil && b.GVR != nil && a.GVR.String() == b.GVR.String())
}

func sameGlanceTarget(a, b *SelectedResourceTarget) bool {
	return sameResourceType(a, b) && a.Context == b.Context && a.Namespace == b.Namespace && a.Name == b.Name && a.UID == b.UID && a.UnavailableReason == b.UnavailableReason
}

func containerSummary(obj *unstructured.Unstructured) []string {
	var problems, healthy []string
	for _, field := range []string{statusInitContainers, statusContainers} {
		items, _, _ := unstructured.NestedSlice(obj.Object, "status", field)
		for _, val := range items {
			c, ok := val.(map[string]any)
			if !ok {
				continue
			}
			restarts, _, _ := unstructured.NestedInt64(c, "restartCount")
			ready, _, _ := unstructured.NestedBool(c, "ready")
			state := nestedText(c, "state", "waiting", "reason")
			if state == "" {
				state = nestedText(c, "state", "terminated", "reason")
			}
			if field == statusInitContainers && state == "Completed" {
				continue
			}
			if state == "" {
				state = "Not ready"
				if ready {
					state = glanceReady
				}
			}
			line := fmt.Sprintf("%s  ·  %s  ·  %d restarts", nestedText(c, "name"), state, restarts)
			if last := nestedText(c, "lastState", "terminated", "reason"); last != "" {
				line += "  ·  Last exit " + last
			}
			if !ready {
				problems = append(problems, line)
			} else {
				healthy = append(healthy, line)
			}
		}
	}
	problems = append(problems, healthy...)
	return problems[:min(2, len(problems))]
}
