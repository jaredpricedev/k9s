// SPDX-License-Identifier: Apache-2.0
// Modified for k9+; see NOTICE.
package view

import (
	"strings"

	"github.com/derailed/k9s/internal/config"
	"github.com/derailed/k9s/internal/logstream"
	"github.com/derailed/k9s/internal/ui"
	"github.com/derailed/tcell/v2"
	"github.com/derailed/tview"
)

const (
	packsCommand    = "packs"
	appBoardCommand = "appboard"
	glanceCommand   = "glance"
	packChecks      = "Checks"
	packCLI         = "kubectl"
	packScripts     = "Scripts"
)

var packTabs = []string{paletteTabs[0], paletteTabs[1], packChecks, packCLI, packScripts}

func (p *actionPalette) guideFor(a *ui.ActionDescriptor) string {
	if p.packs && len(a.SearchTerms) > 0 {
		return a.SearchTerms[0]
	}
	return workflowGuide(a.ID)
}

// Reuse the same workflow availability, plugin scope, actor preflight and
// destination checks as direct launches. Search text is never executable.
func (p *actionPalette) packCatalog() []ui.ActionDescriptor {
	var packs []ui.ActionDescriptor
	builtins := p.workflowCatalog()
	for i := range builtins {
		item := builtins[i]
		switch item.Shortcut {
		case ":troubleshoot", ":timeline", ":pressure", ":tls", ":rollout", ":job-review", ":network-review", ":storage", ":gitops":
			item.Category = packChecks
			packs = append(packs, item)
		}
	}
	if v, ok := p.owner.(ResourceViewer); ok && v.GetTable() != nil && v.GetTable().browser != nil {
		packs = append(packs, commandPacks(v.GetTable().browser, &p.target)...)
	}
	actions := p.owner.Actions()
	options := ui.ActionContext{ReadOnly: p.app.Config.IsReadOnly(), SelectionReason: p.target.UnavailableReason}
	descriptors := ui.DescribeActions(actions, options)
	for i := range descriptors {
		a := descriptors[i]
		binding, ok := actions.Get(a.Key)
		if !ok || !binding.Opts.Plugin || binding.PackAction == nil {
			continue
		}
		a.Category = packScripts
		a.ID = "script." + a.ID
		a.Handler = binding.PackAction
		a.RequiresSelection = true
		a.SearchTerms = []string{"External: " + logstream.SafeText(binding.PackPreview) + " · Review your local plugin definition. Confirmation required."}
		packs = append(packs, a)
	}
	return packs
}

// Fixed argv only. For local Bash and multi-command packs use the existing
// plugin configuration, where script content stays outside the browser.
func commandPacks(r Runner, t *SelectedResourceTarget) []ui.ActionDescriptor {
	if t.Err() != nil || t.Namespace == "" || t.UID == "" {
		return nil
	}
	var result []ui.ActionDescriptor
	add := func(id, label string, args ...string) {
		args = append(args, "--namespace", t.Namespace, "--request-timeout=12s")
		confirm := true
		desc := packCLI + " " + strings.Join(args, " ")
		plugin := config.Plugin{Description: desc, Command: packCLI, Args: args, Confirm: &confirm, Background: true}
		result = append(result, ui.ActionDescriptor{ID: "pack." + id, Label: label, Category: packCLI, Shortcut: "Run CLI",
			SearchTerms: []string{desc}, RequiresSelection: true, Discoverable: true, Handler: commandPackAction(r, &plugin)})
	}
	switch t.GVR.String() {
	case podCmd:
		add("previous", "Previous crash logs", "logs", t.Name, "--previous", "--all-containers", "--prefix", "--tail=60")
		add("logs", "Recent logs across containers", "logs", t.Name, "--all-containers", "--prefix", "--since=15m", "--tail=100")
	case "apps/v1/deployments", "apps/v1/daemonsets", "apps/v1/statefulsets":
		add("revisions", "Rollout revisions", "rollout", "history", t.GVR.R()+"/"+t.Name)
	case "v1/services":
		add("endpoints", "EndpointSlice membership", "get", "endpointslices", "-l", "kubernetes.io/service-name="+t.Name, "-o", "wide")
	}
	return result
}

func commandPackAction(r Runner, plugin *config.Plugin) ui.ActionHandler {
	return func(*tcell.EventKey) *tcell.EventKey {
		inv, err := capturePluginInvocation(r, plugin)
		if err != nil {
			r.App().Flash().Err(err)
			return nil
		}
		inv.packOutput = true
		inv.execute(nil)
		return nil
	}
}

// The background runner bounds stdout at 32 KiB. Keep it in this view only.
// Never send log text to a flash, history entry or operation receipt.
func (i *pluginInvocation) showPackOutput(output string) {
	app := i.runner.App()
	if !app.IsRunning() || !i.current() {
		return
	}
	table, ok := i.runner.(ResourceViewer)
	if !ok || resolveSelectedResource(table, i.contextName).UID != i.target.UID {
		return
	}
	result := NewPicker()
	_, _, width, _ := app.Content.GetRect()
	if output == "" {
		output = "Command returned no output."
	}
	for _, line := range strings.Split(output, "\n") {
		safe := tview.Escape(logstream.SafeText(line))
		for _, part := range tview.WordWrap(safe, max(20, width-6)) {
			result.AddItem(part, "", 0, nil)
		}
	}
	if err := app.inject(result, false); err != nil {
		app.Flash().Err(err)
		return
	}
	result.SetTitle(" kubectl  ·  " + tview.Escape(i.path) + "  ·  Esc Back ")
}
