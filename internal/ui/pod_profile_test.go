// SPDX-License-Identifier: Apache-2.0
// Modified for k9+; see NOTICE.

package ui

import (
	"testing"

	"github.com/derailed/k9s/internal/config"
	"github.com/derailed/tcell/v2"
	"github.com/stretchr/testify/require"
)

func TestPodProfileKeepsPeaksGapsAndZeroesSeparate(t *testing.T) {
	var series podProfile
	for i, val := range []string{"-1", "n/a", "0", "0", "4", "2", "91", "3"} {
		series.observe(i, 48, val)
	}
	require.Equal(t, 6, series.n)
	require.EqualValues(t, 91, series.peak)
	require.False(t, series.seen[0])
	require.True(t, series.seen[1])
	require.EqualValues(t, 0, series.cells[1])
	require.EqualValues(t, 4, series.cells[2])
	sc := tcell.NewSimulationScreen("UTF-8")
	require.NoError(t, sc.Init())
	t.Cleanup(sc.Fini)
	colors := config.DefaultSemanticPalette()
	series.draw(sc, 0, 0, 48, 7, colors.Focus, &colors)
	for i, want := range []rune{'·', '─', '▁', '█'} {
		got, _, style, _ := sc.GetContent(i, 0)
		require.Equal(t, want, got)
		_, _, attr := style.Decompose()
		require.Equal(t, i == 3, attr&tcell.AttrUnderline != 0)
	}
}
