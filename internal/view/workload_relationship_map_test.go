// SPDX-License-Identifier: Apache-2.0
// Modified for k9+; see NOTICE.

package view

import (
	"context"
	"strings"
	"testing"

	"github.com/derailed/tcell/v2"
	"github.com/derailed/tview"
	"github.com/stretchr/testify/require"
)

func TestRelationshipMapGroupsPreserveIdentity(t *testing.T) {
	first := relationshipRef("", inspectionPodKind, "ops", "target", "Matches service selector")
	first.uid = "original"
	second := first
	second.uid = "replacement-workload"
	refs := []inspectionReference{first, {notice: "[red] visibility unavailable Bearer secret.token.test"}, second, relationshipRef("", relationshipService, "ops", "web", "Referenced backend")}
	p := &relatedPicker{Picker: NewPicker()}
	p.SetBorder(true)
	p.ShowSecondaryText(false)
	p.setRelationships(nil, "deployments ops/app", refs)
	screen := drawnText(t, p, 80, 22)
	require.Contains(t, screen, "Links 3")
	require.Contains(t, screen, "UID original")
	require.NotContains(t, screen, "secret.token.test")
	keys := func(key tcell.Key, r rune) {
		p.InputHandler()(tcell.NewEventKey(key, r, tcell.ModNone), func(tview.Primitive) {})
	}
	keys(tcell.KeyTab, 0)
	require.Equal(t, 2, p.GetItemCount())
	chosen := -1
	p.SetSelectedFunc(func(i int, _, _ string, _ rune) { chosen = i })
	keys(tcell.KeyRune, 'j')
	keys(tcell.KeyEnter, 0)
	require.Equal(t, second.uid, p.refAt(chosen).uid)
	ctx, cancel := context.WithCancel(t.Context())
	defer cancel()
	p.cancel = cancel
	keys(tcell.KeyRune, 'c')
	require.ErrorIs(t, ctx.Err(), context.Canceled)
	require.NotEmpty(t, p.refAt(0).notice)
	require.Contains(t, drawnText(t, p, 55, 14), "Coverage note")
	keys(tcell.KeyBacktab, 0)
	require.Equal(t, relationshipService, p.refAt(0).ref.Kind)
	keys(tcell.KeyRune, 'a')
	require.Equal(t, len(refs), p.GetItemCount())
	require.Nil(t, p.refAt(-1))
}

func TestRelationshipMapLongEvidence(t *testing.T) {
	p := &relatedPicker{Picker: NewPicker()}
	p.SetBorder(true)
	p.ShowSecondaryText(false)
	ref := relationshipRef("", inspectionPodKind, "ops", "p", strings.Repeat("details ", 60)+"tail")
	p.setRelationships(nil, "ops/p", []inspectionReference{ref})
	screen := drawnText(t, p, 48, 15)
	require.Contains(t, screen, "n/p detail")
	for range p.outline.pages {
		p.InputHandler()(tcell.NewEventKey(tcell.KeyRune, 'n', tcell.ModNone), func(tview.Primitive) {})
	}
	require.Contains(t, drawnText(t, p, 48, 15), "tail")
}
