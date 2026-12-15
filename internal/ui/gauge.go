// SPDX-License-Identifier: Apache-2.0
// Modified for k9+; see NOTICE.

package ui

import (
	"fmt"
	"math"

	"github.com/derailed/k9s/internal/config"
	"github.com/derailed/tcell/v2"
)

// Gauge draws a 15 by 7 cell ring with two square pixels per terminal cell.
// The number is always printed, including on monochrome terminals.
func Gauge(sc tcell.Screen, x, y, done, total int, ink, track, surface, text config.Color) {
	if total <= 0 {
		return
	}
	base, active, muted := surface.Color(), ink.Color(), track.Color()
	fraction := float64(done) / float64(total)
	pixel := func(dx, dy int) tcell.Color {
		xx, yy := float64(dx-7), float64(dy)-6.5
		distance := math.Hypot(xx, yy)
		if distance < 4.15 || distance > 7.5 {
			return base
		}
		a := math.Atan2(xx, -yy)
		if a < 0 {
			a += math.Pi * 2
		}
		color := muted
		if a < math.Pi*2*fraction {
			color = active
		}
		weight := min(1., distance-4.15, 7.5-distance)
		if weight == 1 || color.Hex() < 0 || base.Hex() < 0 {
			return color
		}
		r, g, b := color.RGB()
		u, v, w := base.RGB()
		mix := func(a, z int32) int32 { return z + int32(weight*float64(a-z)) }
		return tcell.NewRGBColor(mix(r, u), mix(g, v), mix(b, w))
	}
	for dx := range 15 {
		for dy := range 7 {
			upper, lower := pixel(dx, dy*2), pixel(dx, dy*2+1)
			if upper == base && lower == base {
				continue
			}
			sc.SetContent(x+dx, y+dy, '▀', nil, tcell.StyleDefault.Foreground(upper).Background(lower))
		}
	}
	// A partially ready group must never round up to 100%.
	label := fmt.Sprintf("%d%%", done*100/total)
	paintLabel(sc, x+4, y+3, 7, label, text, surface)
}
