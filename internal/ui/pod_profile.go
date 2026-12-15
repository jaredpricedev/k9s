// SPDX-License-Identifier: Apache-2.0
// Modified for k9+; see NOTICE.

package ui

import (
	"strconv"

	"github.com/derailed/k9s/internal/config"
	"github.com/derailed/tcell/v2"
)

// Each bin is the maximum sampled value in a contiguous slice of the sorted
// table. The three series scale independently. A gap is unknown, never zero.
type podProfile struct {
	cells [24]int64
	seen  [24]bool
	peak  int64
	n     int
}

func (p *podProfile) observe(index, total int, sample string) {
	n, err := strconv.ParseInt(sample, 10, 40)
	if err != nil || n < 0 {
		return
	}
	bin := index * min(total, len(p.cells)) / total
	p.seen[bin] = true
	p.cells[bin] = max(n, p.cells[bin])
	p.peak = max(p.peak, n)
	p.n++
}

func (p *podProfile) draw(sc tcell.Screen, x, y, total, selected int, color config.Color, pal *config.SemanticPalette) {
	bins := min(len(p.cells), total)
	if bins == 0 {
		return
	}
	for i := range bins {
		r, fg := '·', pal.Muted
		if p.seen[i] {
			r = '─'
			if n := p.cells[i]; n > 0 {
				r, fg = '▁'+rune((n*8-1)/p.peak), color
			}
		}
		style := tcell.StyleDefault.Foreground(fg.Color()).Background(pal.Panel.Color())
		if selected > 0 && (selected-1)*bins/total == i {
			style = style.Background(pal.Selected.Color()).Underline(true)
		}
		sc.SetContent(x+i, y, r, nil, style)
	}
}
