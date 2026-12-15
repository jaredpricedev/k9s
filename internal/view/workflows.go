// SPDX-License-Identifier: Apache-2.0
// Modified for k9+; see NOTICE.

package view

import (
	"strings"

	"github.com/derailed/k9s/internal/client"
	"github.com/derailed/k9s/internal/config"
	"github.com/derailed/k9s/internal/ui"
	"github.com/derailed/tcell/v2"
	"github.com/derailed/tview"
)

type paletteMode uint8

const (
	paletteActions paletteMode = iota
	paletteResources
	paletteNewTab
	paletteWorkflows
	workflowsCommand = "workflows"
)

var workflowTabs = []string{"All", "Pinned", "Triage", "Release", "Network", "Access", "Platform", "Workspace"}

// Only built-in review and navigation commands belong here. Never discover a
// plugin by its display name, and never run a command assembled from the query.
type workflowSpec struct {
	group                 int
	command, title, guide string
}

var workflows = []workflowSpec{
	{2, "troubleshoot", "Investigate a failure", "Inspect conditions, container exits and Kubernetes events in one snapshot."},
	{2, timelineCommand, "Incident timeline", "Order condition changes, container exits and repeated events by their reported times."},
	{2, "pulse", "Cluster pulse", "Follow live resource health, metric trends and gaps in API coverage."},
	{2, "pressure", "Debug CPU and memory", "Check requests, limits, metrics and recent OOM terminations."},
	{2, "compare", "Compare observations", "Capture a baseline and compare it to a later state of this resource."},
	{2, "history-review", "Historical usage", "Choose a metrics provider and a time window for the selected Pod."},
	{2, "evidence", "Capture evidence", "Preview a portable investigation bundle before exporting it."},
	{3, "rollout", "Track a rollout", "Review replica counts, controller revisions and rollout conditions."},
	{3, "job-review", "Review scheduled jobs", "Follow a CronJob or Job through runs and owned Pods."},
	{3, "gitops", "Trace GitOps ownership", "Inspect Flux and Argo CD controller references and reconciliation evidence."},
	{3, "helm", "Browse Helm releases", "Explore installed Helm charts and their release history."},
	{3, "config-review", "Configuration references", "Trace ConfigMap and Secret references without loading Secret values."},
	{3, "review", "Compare a manifest", "Choose a local manifest to compare against the active destination."},
	{3, "changeset", "Review a change set", "Inspect changes, ownership and outcomes for a retained manifest."},
	{4, "network-review", "Trace a Service", "Follow a Service to endpoints, routes and configured policies."},
	{4, "dependency-review", "Dependency evidence", "Follow explicit references and reported relationships for a Service."},
	{4, "cilium", "Hubble flows", "Check Relay status and browse observed network traffic."},
	{4, "tls", "Certificate details", "Inspect certificate dates and identities for an Ingress, Secret or Certificate."},
	{5, vaultCommand, "Unseal Vault Pods", "Runbook for a single StatefulSet. Check seal status, enter masked Shamir shares once and verify each Pod."},
	{5, "access", "Check permissions", "Ask one RBAC authorization question. Edit the question before submitting it."},
	{5, "security-review", "Workload security", "Review declared privileges, service accounts and container isolation settings."},
	{6, "capacity", "Capacity and autoscaling", "Review requests, usage, constraints and autoscaling evidence."},
	{6, "storage", "Storage diagnosis", "Trace volumes and claims. Review capacity and expansion prerequisites."},
	{6, "maintenance", "Node maintenance", "Preview workload impact and disruption budgets before node maintenance."},
	{6, "operator-review", "Operator status", "Review supported controller conditions and their sources."},
	{6, "upgrade-readiness", "Upgrade readiness", "Collect scoped evidence for a Kubernetes upgrade review."},
	{6, "backup-review", "Backup coverage", "Enter the Velero controller namespace to inspect backups."},
	{6, "providers", "Integration providers", "Check which external evidence sources are available."},
	{6, "diagnostics", "Capability diagnostics", "Choose a specific check for metrics, discovery or integration access."},
	{7, "daily", "Daily findings", "Triage the findings queue for a saved scope."},
	{7, "workspace", "Saved workspaces", "Switch between saved scopes, searches and resource pins."},
	{7, "fleet", "Compare two clusters", "Choose two explicit contexts and compare their observations side by side."},
	{7, "activity", "Application activity", "Review activity in the current workspace scope."},
	{7, "inventory", "Scoped inventory", "Search observed resources by kind, namespace, status and name."},
	{7, "operations", "Operation history", "Review recorded operations and their outcomes."},
	{7, "sessions", "Local sessions", "Find active port forwards and local debug sessions."},
	{7, "connection", "Connection health", "Check the destination, connectivity and last connection error."},
}

func workflowGuide(id string) string {
	for _, spec := range workflows {
		if id == "workflow."+spec.command {
			return spec.guide
		}
	}
	return ""
}

func (p *actionPalette) workflowCatalog() []ui.ActionDescriptor {
	byCommand := make(map[string]*ui.ActionDescriptor)
	catalog := actionCatalog(p.owner, p.app)
	for i := range catalog {
		item := &catalog[i]
		if item.Key == 0 && strings.HasPrefix(item.Shortcut, ":") {
			name, _, _ := strings.Cut(item.Shortcut[1:], " ")
			byCommand[name] = item
		}
	}
	target := actionTarget(p.owner, p.app.Config.ActiveContextName())
	result := make([]ui.ActionDescriptor, 0, len(workflows))
	for _, spec := range workflows {
		command := spec.command
		item := ui.ActionDescriptor{ID: "workflow." + command, Category: workflowTabs[spec.group], Shortcut: ":" + command, Label: spec.title, Discoverable: true}
		if src := byCommand[command]; src != nil {
			item.Handler, item.UnavailableReason, item.RequiresSelection = src.Handler, src.UnavailableReason, src.RequiresSelection
		}
		switch command {
		case "pulse", "helm", "cilium", "operations", accessCommandName:
			item.Handler = func(*tcell.EventKey) *tcell.EventKey { p.app.gotoResource(command, "", true, true); return nil }
		case gitopsCommandToken:
			item.RequiresSelection = true
			if target.Err() != nil || target.UID == "" || target.GVR.R() == client.SecGVR.R() {
				item.UnavailableReason = "Select a non-Secret resource with a captured UID"
			}
			item.Handler = func(*tcell.EventKey) *tcell.EventKey { p.app.openGitOpsReview(&target, ""); return nil }
		case changeSetCommandToken:
			v, ok := p.owner.(*desiredReviewView)
			if !ok || !v.current() || v.source.Identity.SHA256 == "" {
				item.UnavailableReason = "Open a manifest in :review first"
			}
			item.Handler = func(*tcell.EventKey) *tcell.EventKey { NewCommand(p.app).changeSetCommand(); return nil }
		case maintenanceCommandToken:
			if item.Handler == nil {
				if _, ok := p.owner.(ResourceViewer); !ok || maintenanceTargetError(&target) != nil {
					item.UnavailableReason = "Select a native Node for maintenance review"
				}
				item.RequiresSelection = true
				item.Handler = func(*tcell.EventKey) *tcell.EventKey { NewCommand(p.app).maintenanceCommand(); return nil }
			}
		case operatorCommandToken:
			if err := operatorTargetError(&target); err != nil {
				item.UnavailableReason = err.Error()
			}
		}
		if item.Handler == nil {
			item.UnavailableReason = "Open a resource list and select a compatible resource"
		}
		result = append(result, item)
	}
	return result
}

func (p *actionPalette) drawWorkflowGuide(screen tcell.Screen, x, y, h int) {
	s := p.app.Styles.Semantic()
	bg := s.Canvas.Color()
	w := p.guideWidth
	for dy := range h {
		for dx := range w {
			screen.SetContent(x+dx, y+dy, ' ', nil, tcell.StyleDefault.Background(bg))
		}
	}
	row := 1
	write := func(text string, c config.Color, strong bool) {
		for _, line := range tview.WordWrap(tview.Escape(text), w-4) {
			if row >= h {
				return
			}
			if strong {
				line = "[::b]" + line
			}
			tview.Print(screen, line, x+2, y+row, w-4, tview.AlignLeft, config.ReadableForeground(c.Color(), bg))
			row++
		}
	}
	current := p.GetCurrentItem()
	if current < 0 || current >= len(p.entries) {
		write("SEARCH TIPS", s.Focus, true)
		row++
		write("Search by symptom, task or command. Try OOM, certificate or rollout.", s.Text, false)
		return
	}
	a := p.entries[current].action
	write(strings.ToUpper(a.Category), s.Category, true)
	row++
	write(a.Label, s.Text, true)
	write(a.Shortcut, s.Focus, true)
	row++
	write(workflowGuide(a.ID), s.Text, false)
	row++
	switch {
	case !a.Available():
		write("REQUIRES", s.Warning, true)
		write(a.UnavailableReason, s.Text, false)
	case a.RequiresSelection:
		write("SELECTED RESOURCE", s.Muted, true)
		write(p.target.Path(), s.Text, false)
	default:
		write("CONTEXT", s.Muted, true)
		write(p.contextName, s.Text, false)
	}
}
