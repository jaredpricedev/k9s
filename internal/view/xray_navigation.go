// SPDX-License-Identifier: Apache-2.0
// Modified for k9+; see NOTICE.

package view

import (
	"fmt"
	"slices"
	"strings"

	"github.com/derailed/k9s/internal/client"
	"github.com/derailed/k9s/internal/config"
	"github.com/derailed/k9s/internal/ui"
	"github.com/derailed/k9s/internal/xray"
	"github.com/derailed/tcell/v2"
	"github.com/derailed/tview"
)

func xrayIdentity(node *tview.TreeNode) string {
	if node == nil {
		return ""
	}
	spec, ok := node.GetReference().(xray.NodeSpec)
	if !ok {
		return ""
	}
	return spec.AsGVR() + "|" + spec.AsPath()
}

func xrayFlagged(node *tview.TreeNode) bool {
	spec, ok := node.GetReference().(xray.NodeSpec)
	return ok && (spec.Status() == xray.ToastStatus || spec.Status() == xray.MissingRefStatus)
}

// applyTree runs on the terminal dispatcher. Use the entire typed lineage so
// same-named Secrets and ConfigMaps cannot exchange the selected actions.
func (x *Xray) applyTree(source *xray.TreeNode) {
	chosen := xrayIdentity(x.GetCurrentNode())
	expanded := make(map[string]bool, len(x.nodes))
	for _, n := range x.nodes {
		if len(n.GetChildren()) > 0 {
			expanded[xrayIdentity(n)] = n.IsExpanded()
		}
	}
	x.nodes = nil
	x.parents = make(map[*tview.TreeNode]*tview.TreeNode)
	x.faults = 0
	x.ClearSelection()
	x.SetRoot(nil)
	if source == nil {
		x.refreshActions()
		return
	}
	var target *tview.TreeNode
	styles := x.app.Styles.Semantic()
	var icons map[string]string
	if !x.app.Config.K9s.UI.NoIcons {
		icons = xray.EmojiInfo()
	}
	var build func(*xray.TreeNode, *tview.TreeNode) *tview.TreeNode
	build = func(n *xray.TreeNode, parent *tview.TreeNode) *tview.TreeNode {
		node := xrayLabel(n, &styles, icons)
		id := xrayIdentity(node)
		open, known := expanded[id]
		if !known {
			open = parent == nil || x.ExpandNodes()
		}
		node.SetExpanded(open)
		x.parents[node] = parent
		x.nodes = append(x.nodes, node)
		if xrayFlagged(node) {
			x.faults++
		}
		if id == chosen {
			target = node
		}
		for _, c := range n.Children {
			node.AddChild(build(c, node))
		}
		return node
	}
	root := build(source, nil)
	x.SetRoot(root)
	if target == nil {
		target = root
	}
	x.selectBranch(target)
}

func xrayLabel(n *xray.TreeNode, styles *config.SemanticPalette, icons map[string]string) *tview.TreeNode {
	_, name := client.Namespaced(n.ID)
	kind := n.GVR.R()
	label, color := kind+" / "+name, styles.Text
	if n.IsRoot() {
		label, color = kind, styles.Focus
	} else if n.GVR == client.NsGVR {
		color = styles.Category
	}
	if icon := icons[kind]; icon != "" {
		label = icon + " " + label
	}
	if info := n.Extras[xray.InfoKey]; info != "" {
		label += "   " + info
	}
	if !n.IsLeaf() {
		label += fmt.Sprintf("   (%d)", n.CountChildren())
	}
	switch n.Extras[xray.StatusKey] {
	case xray.ToastStatus:
		label, color = "! flagged   "+label, styles.Failure
	case xray.MissingRefStatus:
		label, color = "! missing ref   "+label, styles.Warning
	case xray.CompletedStatus:
		label, color = label+"   completed", styles.Muted
	}
	node := tview.NewTreeNode(tview.Escape(label)).SetReference(n.Spec()).SetColor(color.Color()).SetIndent(2)
	node.SetSelectedFunc(func() { node.SetExpanded(!node.IsExpanded()) })
	return node
}

func (x *Xray) selectBranch(n *tview.TreeNode) {
	if n == nil {
		return
	}
	for parent := x.parents[n]; parent != nil; parent = x.parents[parent] {
		parent.Expand()
	}
	x.SetCurrentNode(n)
	x.nodeChanged(n)
}

func (x *Xray) leftCmd(*tcell.EventKey) *tcell.EventKey {
	n := x.GetCurrentNode()
	if n != nil && n.IsExpanded() && len(n.GetChildren()) > 0 {
		n.Collapse()
	} else {
		x.selectBranch(x.parents[n])
	}
	return nil
}

func (x *Xray) rightCmd(*tcell.EventKey) *tcell.EventKey {
	if n := x.GetCurrentNode(); n != nil && len(n.GetChildren()) > 0 {
		if !n.IsExpanded() {
			n.Expand()
		} else {
			x.selectBranch(n.GetChildren()[0])
		}
	}
	return nil
}

func (x *Xray) jumpIssue(step int) func(*tcell.EventKey) *tcell.EventKey {
	return func(*tcell.EventKey) *tcell.EventKey {
		start, n := slices.Index(x.nodes, x.GetCurrentNode()), len(x.nodes)
		for offset := 1; offset <= n; offset++ {
			node := x.nodes[(start+step*offset+n)%n]
			if xrayFlagged(node) {
				x.selectBranch(node)
				return nil
			}
		}
		x.app.Flash().Info("No flagged branches in this view")
		return nil
	}
}

func (x *Xray) Draw(sc tcell.Screen) {
	if ui.DrawTaskSizeNotice(sc, x.Box) {
		return
	}
	p := x.app.Styles.Semantic()
	x.SetBackgroundColor(p.Canvas.Color())
	x.SetGraphicsColor(p.Muted.Color())
	x.Tree.Draw(sc)
	// tview can move to an ancestor when collapse-all hides the cursor.
	// Its implicit selection adjustment does not fire the normal callback.
	if spec := x.selectedSpec(); spec != nil && spec.AsPath() != x.GetSelectedItem() {
		x.nodeChanged(x.GetCurrentNode())
	}
	left, top, w, h := x.GetRect()
	overviewFill(sc, left, top, w, p.Panel)
	ns := x.model.GetNamespace()
	if client.IsAllNamespaces(ns) {
		ns = client.NamespaceAll
	}
	title := "XRay / " + x.gvr.R() + " / " + ns
	if q := x.CmdBuff().GetText(); q != "" {
		title += "   /" + q
	}
	status, color := fmt.Sprintf("%d flagged", x.faults), p.Muted
	if x.faults > 0 {
		color = p.Warning
	}
	if x.GetRoot() == nil {
		status = "Waiting"
		if x.snapshot != nil {
			status = "No results"
		}
	}
	if x.loadFailed {
		status, color = "Read failed", p.Warning
		if x.GetRoot() != nil {
			status = "Stale / read failed"
		}
	}
	overviewPrint(sc, title, left+1, top, w-len(status)-3, p.Focus.Color())
	overviewPrint(sc, status, left+w-len(status)-1, top, len(status), color.Color())
	if x.GetRoot() == nil {
		message := "Waiting for the first read"
		if !x.CmdBuff().Empty() {
			message = "No matching branches. Esc clears filter."
		}
		if x.loadFailed {
			message = "Unable to read resources. Check access."
		}
		overviewPrint(sc, message, left+1, top+h/2, w-2, p.Muted.Color())
	}
	overviewFill(sc, left, top+h-2, w, p.Panel)
	if spec := x.selectedSpec(); spec != nil {
		path := []string{}
		for i := len(spec.Paths) - 1; i >= 0; i-- {
			_, name := client.Namespaced(spec.Paths[i])
			path = append(path, name)
		}
		label := strings.Join(path, " / ")
		if tview.TaggedStringWidth(label) > w-4 {
			label = spec.GVR().R() + " / " + spec.Path()
		}
		overviewPrint(sc, "> "+label, left+1, top+h-2, w-2, p.Text.Color())
	}
	overviewPrint(sc, "F3/F5 issues  Space branch  x all  / filter  Left parent  Right child", left+1, top+h-1, w-2, p.Focus.Color())
}
