// SPDX-License-Identifier: Apache-2.0
// Modified for k9+; see NOTICE.

package view

import (
	"slices"
	"sort"
	"strings"

	"github.com/derailed/k9s/internal/client"
	"github.com/derailed/k9s/internal/dao"
	"github.com/derailed/k9s/internal/ui"
	"github.com/derailed/tcell/v2"
	"github.com/derailed/tview"
)

var resourceTabs = []string{"All", "Pinned", "Workload", "Network", "Storage", "Config", "Cluster", "Custom"}

func (a *App) resourcePickerCmd(event *tcell.EventKey) *tcell.EventKey {
	return a.openPalette(event, true)
}

// Enumerate the local discovery snapshot, including custom kinds. Only offer
// commands that still map to the exact registered resource. The regular command
// path handles namespace selection, list permissions, errors and history.
func (a *App) resourceCatalog() []ui.ActionDescriptor {
	if a.command == nil || a.command.alias == nil {
		return nil
	}
	var entries []ui.ActionDescriptor
	for _, gvr := range dao.MetaAccess.AllGVRs() {
		meta, err := dao.MetaAccess.MetaFor(gvr)
		if err != nil || !dao.IsK8sMeta(meta) || !slices.Contains(meta.Verbs, "list") || strings.Contains(meta.Name, "/") {
			continue
		}
		command := gvr.String()
		resolved, ok := a.command.alias.Aliases.Get(command)
		if !ok || resolved.String() != command {
			continue
		}
		category := resourceCategory(gvr, dao.IsCRD(meta))
		label := meta.Kind
		if label == "" {
			label = gvr.R()
		}
		if len(meta.ShortNames) > 0 {
			label += "  (" + strings.Join(meta.ShortNames, ", ") + ")"
		}
		entries = append(entries, ui.ActionDescriptor{
			ID: "jump." + command, Category: category, Label: label, Shortcut: ":" + command, Discoverable: true,
			SearchTerms: append([]string{meta.Kind, meta.SingularName, gvr.R(), command}, meta.ShortNames...),
			Handler: func(*tcell.EventKey) *tcell.EventKey {
				a.gotoResource(command, "", true, true)
				return nil
			},
		})
	}
	sort.Slice(entries, func(i, j int) bool {
		left, right := entries[i], entries[j]
		if left.Category != right.Category {
			return slices.Index(resourceTabs, left.Category) < slices.Index(resourceTabs, right.Category)
		}
		if left.Label != right.Label {
			return left.Label < right.Label
		}
		return left.Shortcut < right.Shortcut
	})
	return entries
}

func resourceCategory(gvr *client.GVR, custom bool) string {
	if custom {
		return "Custom"
	}
	switch gvr.G() {
	case client.DpGVR.G(), "batch", "autoscaling", "policy":
		return "Workload"
	case "networking.k8s.io", "discovery.k8s.io":
		return "Network"
	case "storage.k8s.io":
		return "Storage"
	case "rbac.authorization.k8s.io":
		return "Config"
	case "":
		switch gvr.R() {
		case client.PodGVR.R(), "replicationcontrollers":
			return "Workload"
		case "services", "endpoints":
			return "Network"
		case "persistentvolumes", "persistentvolumeclaims":
			return "Storage"
		case "configmaps", client.SecGVR.R(), "serviceaccounts", "limitranges", "resourcequotas":
			return "Config"
		}
	}
	return "Cluster"
}

// Flash messages temporarily replace navigation hints. Never advertise
// shortcuts for the underlying page while a prompt or a modal owns input.
func (a *App) drawNavigation(sc tcell.Screen, x, y, width int) {
	if a.Content.IsTopDialog() || a.Content.GetPrimitive(actionsCommand) != nil {
		return
	}
	items := [][2]string{{":", "Command"}, {"-", "Last view"}, {"Ctrl-E", "Header"}, {"Ctrl-G", "Path"}}
	if _, ok := a.Content.Top().(ResourceViewer); ok {
		items = append([][2]string{{":", "Command"}, {"[ ]", "History"}}, items[1:]...)
	}
	if _, ok := a.Content.Top().(actionOwner); ok {
		items = append([][2]string{{"F1", "Resources"}, {"F8", "Workflows"}}, items...)
	}
	if a.Prompt().InCmdMode() {
		items = [][2]string{{"Enter", "Apply"}, {"Esc", "Cancel"}, {"Ctrl-U", "Clear"}, {"Tab", "Complete"}, {"Up/Down", "Suggestions"}}
	}
	s := a.Styles.Semantic()
	pos := 2
	for _, item := range items {
		size := len(item[0]) + 1 + len(item[1])
		if pos+size >= width {
			break
		}
		tview.Print(sc, "[::b]"+tview.Escape(item[0]), x+pos, y, len(item[0]), tview.AlignLeft, s.Focus.Color())
		tview.Print(sc, item[1], x+pos+len(item[0])+1, y, len(item[1]), tview.AlignLeft, s.Muted.Color())
		pos += size + 3
	}
}
