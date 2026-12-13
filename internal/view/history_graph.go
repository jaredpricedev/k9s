// SPDX-License-Identifier: Apache-2.0
// Modified for k9+; see NOTICE.

package view

import (
	"fmt"
	"math"
	"strings"

	"github.com/derailed/k9s/internal/observability"
)

// Use fixed time buckets over the requested interval. Never connect a gap or
// stretch the observed part of a partial response to fill the whole window.
func historyGraph(r *observability.Request, samples []observability.Sample, plain bool) string {
	span := r.End.Sub(r.Start)
	if span <= 0 {
		return ""
	}
	const width = 24
	var peaks [width]float64
	var seen [width]bool
	peak := 0.0
	count := 0
	for _, s := range samples {
		if s.Timestamp.Before(r.Start) || s.Timestamp.After(r.End) || math.IsNaN(s.Value) || math.IsInf(s.Value, 0) || s.Value < 0 {
			continue
		}
		idx := min(width-1, int(float64(s.Timestamp.Sub(r.Start))/float64(span)*width))
		if !seen[idx] {
			count++
		}
		seen[idx] = true
		peaks[idx] = max(peaks[idx], s.Value)
		peak = max(peak, s.Value)
	}
	if count == 0 {
		return ""
	}
	levels := []rune(".▁▂▃▄▅▆▇█")
	if plain {
		levels = []rune(".:-=+*#%@")
	}
	var b strings.Builder
	b.WriteString("\n  |")
	for i, v := range peaks {
		switch {
		case !seen[i]:
			b.WriteByte(' ')
		case v == 0:
			b.WriteRune(levels[0])
		default:
			b.WriteRune(levels[max(1, int(math.Ceil(v/peak*8)))])
		}
	}
	fmt.Fprintf(&b, "| peak %.4g", peak)
	return b.String()
}
