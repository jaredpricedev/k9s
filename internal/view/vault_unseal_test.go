// SPDX-License-Identifier: Apache-2.0
// Modified for k9+; see NOTICE.
package view

import (
	"bytes"
	"encoding/base64"
	"strings"
	"testing"

	"github.com/derailed/k9s/internal/client"
	"github.com/derailed/k9s/internal/config/mock"
	vault "github.com/derailed/k9s/internal/vaultunseal"
	"github.com/derailed/tcell/v2"
	"github.com/derailed/tview"
	"github.com/stretchr/testify/require"
)

func vaultFixture(t *testing.T) *vaultView {
	t.Helper()
	a := NewApp(mock.NewMockConfig(t))
	v := &vaultView{Box: tview.NewBox(), app: a, active: true, context: a.Config.ActiveContextName(), revision: a.Config.DestinationRevision(), stage: vaultReview,
		plan: &vault.Plan{Namespace: "ops", Name: "vault", ServerName: "vault.ops.svc", Image: "hashicorp/vault:1.20.4", Threshold: 3, Total: 5,
			Nodes: []vault.Node{{Name: "vault-0", State: vault.StateSealed}, {Name: "vault-1", State: vault.StateSkip, Note: "Already unsealed"}}}}
	v.SetRect(0, 0, 126, 28)
	t.Cleanup(v.Stop)
	return v
}
func vaultType(v *vaultView, s string) {
	for _, c := range s {
		v.key(tcell.NewEventKey(tcell.KeyRune, c, 0))
	}
}
func vaultPress(v *vaultView, k tcell.Key) { v.key(tcell.NewEventKey(k, 0, 0)) }

func TestVaultMaskAndCancel(t *testing.T) {
	v := vaultFixture(t)
	vaultPress(v, tcell.KeyEnter)
	ref := v.fields
	require.NotNil(t, ref)
	key := base64.StdEncoding.EncodeToString(bytes.Repeat([]byte{43}, 33))
	for range 3 {
		vaultType(v, key)
		vaultPress(v, tcell.KeyEnter)
	}
	require.Equal(t, vaultEntry, v.stage, "a newline must never submit")
	for _, w := range []int{126, 80, 60} {
		frame := drawnText(t, v, w, 22)
		require.Contains(t, frame, "F9 Unseal 1")
		require.NotContains(t, frame, key[:6])
		require.Equal(t, 3, strings.Count(frame, "************"))
		require.Contains(t, frame, "vault-1")
	}
	require.Empty(t, v.app.CmdBuff().GetText())
	vaultPress(v, tcell.KeyCtrlO)
	vaultPress(v, tcell.KeyF8)
	vaultPress(v, tcell.KeyF9)
	require.Contains(t, v.note, "duplicate")
	vaultPress(v, tcell.KeyEscape)
	require.Nil(t, v.fields)
	require.Equal(t, vaultFields{}, *ref)
	require.NotContains(t, drawnText(t, v, 80, 24), "************")
}
func TestVaultInvalidPasteCannotBecomeValid(t *testing.T) {
	v := vaultFixture(t)
	vaultPress(v, tcell.KeyEnter)
	vaultType(v, "!"+strings.Repeat("a", 66))
	require.True(t, v.fields.lines[0].invalid)
	require.Zero(t, v.fields.lines[0].n)
	vaultPress(v, tcell.KeyF9)
	require.Equal(t, vaultEntry, v.stage)
	vaultPress(v, tcell.KeyCtrlU)
	vaultType(v, strings.Repeat("a", 64))
	vaultPress(v, tcell.KeyF9)
	require.Contains(t, v.note, "Share 1")
	require.Equal(t, vaultEntry, v.stage)
	v.app.Config.K9s.ReadOnly = true
	vaultPress(v, tcell.KeyF9)
	require.Nil(t, v.fields)
	require.Equal(t, vaultDone, v.stage)
}
func TestVaultFullDestinationAndAvailability(t *testing.T) {
	v := vaultFixture(t)
	v.plan.Image = strings.Repeat("registry/", 9) + "vault:very-specific-tag"
	vaultPress(v, tcell.KeyF2)
	frame := drawnText(t, v, 80, 24)
	require.Contains(t, frame, "very-specific-tag")
	vaultPress(v, tcell.KeyEscape)
	require.False(t, v.details)
	target := SelectedResourceTarget{Namespace: "ops", Name: "vault-0", GVR: client.PodGVR, UID: "one"}
	require.Empty(t, vaultAvailability(&target, v.app))
	target.GVR = client.StsGVR
	require.Empty(t, vaultAvailability(&target, v.app))
	target.UID = ""
	require.NotEmpty(t, vaultAvailability(&target, v.app))
	target.UID = "one"
	v.app.Config.K9s.ReadOnly = true
	require.Equal(t, vaultReadOnly, vaultAvailability(&target, v.app))
}

func TestVaultLayoutFollowsStageAndAvailableHeight(t *testing.T) {
	v := vaultFixture(t)
	v.plan.Nodes = append(v.plan.Nodes, vault.Node{Name: "vault-2", State: vault.StateSealed})
	for _, size := range [][2]int{{136, 34}, {80, 24}, {60, 15}, {116, 27}} {
		w, h := size[0], size[1]
		frame := drawnText(t, v, w, h)
		for _, word := range []string{"REVIEW", "vault-0", "vault-2", "2 sealed", "3 of 5 shares", "Enter Add shares"} {
			require.Contains(t, frame, word)
		}
		vaultPress(v, tcell.KeyEnter)
		frame = drawnText(t, v, w, h)
		require.Contains(t, frame, "F9 Unseal 2")
		require.Contains(t, frame, "Paste share")
		vaultPress(v, tcell.KeyEscape)
	}
}
