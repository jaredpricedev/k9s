// SPDX-License-Identifier: Apache-2.0
// Modified for k9+; see NOTICE.

package view

import (
	"testing"

	"github.com/derailed/k9s/internal/hubble"
	"github.com/derailed/k9s/internal/ui"
	"github.com/derailed/tcell/v2"
	"github.com/stretchr/testify/require"
)

func TestHubbleMapDirectionAndDrillDown(t *testing.T) {
	source := hubble.Peer{Pod: "shop/api", Kind: "pod"}
	peer := hubble.Peer{Pod: "db/primary", Kind: "pod"}
	w := newHubbleView(hubble.Scope{Title: source.Pod, Pods: []string{source.Pod}}, false)
	w.session = hubble.NewSession(hubble.Config{}, w.scope, hubble.Query{}, 5)
	add := func(reverse bool, port uint32, verdict string) {
		e := hubble.Event{Source: source, Destination: peer, Protocol: "TCP", DestinationPort: port, Verdict: verdict}
		if reverse {
			e.Source, e.Destination = e.Destination, e.Source
		}
		w.session.Store.Add(e)
	}
	add(true, 5432, hubbleForwarded)
	add(false, 8080, hubbleError)
	add(false, 5432, hubbleForwarded)
	add(false, 5432, hubbleDropped)
	add(false, 5432, hubbleDropped)
	w.render()
	require.Len(t, w.peers, 1)
	require.Equal(t, 2, w.peers[0].drops)
	require.Equal(t, 1, w.peers[0].errors)
	w.key(actionEvent(ui.KeyM))
	require.True(t, w.frozen)
	require.Len(t, w.links, 3)
	require.Equal(t, 3, w.links[0].Count)
	require.Equal(t, 2, w.links[0].drops)
	for _, width := range []int{120, 80, 52, 40} {
		screen := drawnText(t, w, width, 18)
		require.Contains(t, screen, "DROP")
		require.Contains(t, screen, "ERR")
		require.Contains(t, screen, "F3/F5")
		if width >= 52 {
			require.Contains(t, screen, "TCP/5432")
		}
		if width >= 100 {
			require.Contains(t, screen, "VOLUME")
		}
	}
	w.key(actionEvent(tcell.KeyF3))
	row, _ := w.table.GetSelection()
	require.Equal(t, 2, row)
	w.key(actionEvent(tcell.KeyF5))
	w.inspect()
	require.Len(t, w.rows, 3)
	require.Equal(t, uint64(3), w.rows[0].ID)
	w.key(actionEvent(tcell.KeyF3))
	w.inspect()
	require.Equal(t, uint64(4), w.selected.ID)
	for range 5 {
		add(true, 1234, hubbleForwarded)
	}
	w.key(actionEvent(tcell.KeyEscape))
	w.key(actionEvent(tcell.KeyEscape))
	require.Equal(t, hubbleMapMode, w.mode)
	require.Len(t, w.links, 3)
	w.applyFilter("dropped")
	require.Len(t, w.links, 1)
	require.Equal(t, 2, w.links[0].Count)
	w.key(actionEvent(tcell.KeyEscape))
	require.Equal(t, hubblePeersMode, w.mode)
	require.Nil(t, w.drill)
}

func TestHubbleMapMissingPeerAndScope(t *testing.T) {
	w := newHubbleView(hubble.Scope{}, false)
	w.session = hubble.NewSession(hubble.Config{}, w.scope, hubble.Query{}, 3)
	for range 2 {
		w.session.Store.Add(hubble.Event{Source: hubble.Peer{Pod: "apps/pod"}, Destination: hubble.Peer{Kind: "unknown"}})
	}
	w.render()
	w.key(actionEvent(tcell.KeyF3))
	require.False(t, w.frozen)
	w.key(actionEvent(ui.KeyM))
	require.Len(t, w.links, 2)
	w.inspect()
	require.Len(t, w.rows, 1)
	status := newHubbleView(hubble.Scope{}, true)
	status.key(actionEvent(ui.KeyM))
	require.Equal(t, hubbleStatusMode, status.mode)
	require.NotEmpty(t, status.mapAvailability())
}
