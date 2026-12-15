// SPDX-License-Identifier: Apache-2.0
// Modified for k9+; see NOTICE.

package view

import (
	"context"
	"testing"

	"github.com/derailed/k9s/internal"
	"github.com/derailed/k9s/internal/client"
	"github.com/derailed/k9s/internal/config/mock"
	"github.com/derailed/k9s/internal/dao"
	"github.com/derailed/k9s/internal/xray"
	"github.com/derailed/tcell/v2"
	"github.com/derailed/tview"
	"github.com/stretchr/testify/require"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
)

func xrayFixture(t *testing.T) (*Xray, *xray.TreeNode) {
	t.Helper()
	original := dao.MetaAccess
	dao.MetaAccess = dao.NewMeta()
	t.Cleanup(func() { dao.MetaAccess = original })
	for _, gvr := range []*client.GVR{client.PodGVR, client.NsGVR, client.CmGVR, client.SecGVR} {
		dao.MetaAccess.RegisterMeta(gvr.String(), &metav1.APIResource{Name: gvr.R(), Group: gvr.G(), Version: gvr.V()})
	}
	app := NewApp(mock.NewMockConfig(t))
	app.command = NewCommand(app)
	app.Config.K9s.UI.NoIcons = true
	x := NewXray(client.PodGVR).(*Xray)
	require.NoError(t, x.Init(context.WithValue(t.Context(), internal.KeyApp, app)))
	root := xray.NewTreeNode(client.PodGVR, "pods")
	ns := xray.NewTreeNode(client.NsGVR, "-/apps")
	pod := xray.NewTreeNode(client.PodGVR, "apps/api")
	pod.Extras[xray.StatusKey] = xray.ToastStatus
	pod.Extras[xray.InfoKey] = "0/2"
	root.Add(ns)
	ns.Add(pod)
	secret := xray.NewTreeNode(client.SecGVR, "apps/settings")
	secret.Extras[xray.StatusKey] = xray.MissingRefStatus
	pod.Add(secret)
	pod.Add(xray.NewTreeNode(client.CmGVR, "apps/settings"))
	x.snapshot = root
	x.applyTree(root)
	return x, root
}

func TestXrayKeyboardRevealsIssuesAndPreservesTypedSelection(t *testing.T) {
	x, root := xrayFixture(t)
	press := func(key tcell.Key, r rune) {
		x.InputHandler()(tcell.NewEventKey(key, r, tcell.ModNone), func(tview.Primitive) {})
	}
	press(tcell.KeyRune, 'x')
	require.NotContains(t, drawnText(t, x, 80, 21), "0/2")
	press(tcell.KeyF3, 0)
	require.Same(t, client.PodGVR, x.selectedSpec().GVR())
	press(tcell.KeyF3, 0)
	require.Same(t, client.SecGVR, x.selectedSpec().GVR())
	for _, w := range []int{80, 136, 40} {
		frame := drawnText(t, x, w, 21)
		require.Contains(t, frame, "2 flagged")
		require.Contains(t, frame, "missing ref")
		require.Contains(t, frame, "0/2")
		require.NotContains(t, frame, "└")
	}
	x.applyTree(root)
	require.Same(t, client.SecGVR, x.selectedSpec().GVR())
	press(tcell.KeyF5, 0)
	require.Same(t, client.PodGVR, x.selectedSpec().GVR())
	press(tcell.KeyLeft, 0)
	require.NotContains(t, drawnText(t, x, 80, 21), "settings")
	x.applyTree(root)
	require.NotContains(t, drawnText(t, x, 80, 21), "settings")
	press(tcell.KeyRight, 0)
	press(tcell.KeyRight, 0)
	require.Same(t, client.SecGVR, x.selectedSpec().GVR())
	press(tcell.KeyLeft, 0)
	require.Same(t, client.PodGVR, x.selectedSpec().GVR())
}

func TestXraySearchPreservesEvidenceAndNeverActsOnMissingNodes(t *testing.T) {
	x, root := xrayFixture(t)
	_, err := xrayValidate("[")
	require.Error(t, err)
	for _, q := range []string{"settings", "-f stng", "!nomatch"} {
		x.CmdBuff().SetText(q, "", true)
		x.applyTree(x.filter(root))
		frame := drawnText(t, x, 80, 21)
		require.Contains(t, frame, "0/2")
		require.Contains(t, frame, "missing ref")
		require.Contains(t, frame, "configmaps")
	}
	x.jumpIssue(1)(nil)
	x.CmdBuff().SetText("absent", "", true)
	x.applyTree(x.filter(root))
	require.Nil(t, x.GetCurrentNode())
	require.Empty(t, x.GetSelectedPath())
	require.Contains(t, drawnText(t, x, 80, 21), "No matching branches")
	require.Len(t, root.Children[0].Children[0].Children, 2)
	x.resetCmd(nil)
	require.NotNil(t, x.GetCurrentNode())
	require.Contains(t, drawnText(t, x, 80, 21), "missing ref")
}
