// SPDX-License-Identifier: Apache-2.0
// Modified for k9+; see NOTICE.

package view

import (
	"fmt"
	"math"
	"strings"
	"time"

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
	peaks := make([]float64, 0, width)
	const missing = -1.0
	peak := missing
	// The collector retains only strictly increasing timestamps. Walk those
	// samples once, including an observation exactly at End in the last bin.
	for i := range width {
		highest := missing
		end := r.Start.Add(time.Duration(i+1) * span / width)
		for len(samples) > 0 {
			s := samples[0]
			if !s.Timestamp.Before(end) && i < width-1 {
				break
			}
			samples = samples[1:]
			if s.Timestamp.Before(r.Start) || s.Timestamp.After(r.End) || math.IsNaN(s.Value) || math.IsInf(s.Value, 0) || s.Value < 0 {
				continue
			}
			highest = max(highest, s.Value)
		}
		peaks = append(peaks, highest)
		peak = max(peak, highest)
	}
	if peak == missing {
		return ""
	}
	levels := []rune(".▁▂▃▄▅▆▇█")
	if plain {
		levels = []rune(".:-=+*#%@")
	}
	var b strings.Builder
	b.WriteString("\n  |")
	for _, v := range peaks {
		switch {
		case v == missing:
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
