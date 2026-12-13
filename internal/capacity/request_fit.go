// SPDX-License-Identifier: Apache-2.0
// Modified for k9+; see NOTICE.

package capacity

import (
	"fmt"
	"math"
	"sort"
	"strings"
	"time"

	corev1 "k8s.io/api/core/v1"
)

// Compare like-for-like usage and requests for a single sample. Scheduler
// reservations, limits and missing samples would give different denominators.
func (s *Snapshot) requestFit(b *strings.Builder, now time.Time) {
	type entry struct {
		name, cpu, memory string
		peak              float64
	}
	entries := make([]entry, 0, len(s.Pods))
	measured := 0
	for i := range s.Pods {
		pod := &s.Pods[i]
		if pod.Terminal {
			continue
		}
		name := pod.Identity.Namespace + "/" + pod.Identity.Name
		if !pod.Usage.Complete || !pod.Usage.Sample.At(now).Fresh() {
			entries = append(entries, entry{name: name, peak: -2})
			continue
		}
		measured++
		cpu, c := fitLine(pod, corev1.ResourceCPU)
		memory, m := fitLine(pod, corev1.ResourceMemory)
		entries = append(entries, entry{name, cpu, memory, max(c, m)})
	}
	sort.SliceStable(entries, func(i, j int) bool { return entries[i].peak > entries[j].peak })
	b.WriteString("USAGE / REQUESTS\n")
	fmt.Fprintf(b, "%d of %d visible active Pods have fresh, complete samples.\n", measured, len(entries))
	b.WriteString("Highest ratio first. A sample above a request is allowed.\n")
	b.WriteString("Use :history-review on a Pod before resizing.\n")
	if len(entries) == 0 {
		b.WriteString("[?] No active Pods observed. See 6 Evidence.\n")
	}
	for _, e := range entries {
		prefix := "    "
		if e.peak > 1 {
			prefix = "[~] "
		} else if e.peak < 0 {
			prefix = "[?] "
		}
		fmt.Fprintf(b, "\n%s%s\n", prefix, e.name)
		if e.peak == -2 {
			b.WriteString("    No fresh complete sample\n")
			continue
		}
		fmt.Fprintf(b, "    CPU  %s\n    MEM  %s\n", e.cpu, e.memory)
	}
}

func fitLine(pod *Pod, name corev1.ResourceName) (text string, fraction float64) {
	used, ok := pod.Usage.Values[name]
	if !ok || used.Sign() < 0 {
		return "Usage unavailable", -1
	}
	requested, ok := pod.Requests[name]
	if !ok || requested.Sign() <= 0 {
		return used.String() + " used / no positive request", -1
	}
	ratio := used.AsApproximateFloat64() / requested.AsApproximateFloat64()
	if math.IsNaN(ratio) || math.IsInf(ratio, 0) {
		return "Ratio unavailable", -1
	}
	n := int(math.Round(min(1, ratio) * 12))
	bar := strings.Repeat("=", n) + strings.Repeat(".", 12-n)
	return fmt.Sprintf("%s  %6.1f%%   %s / %s", bar, 100*ratio, used.String(), requested.String()), ratio
}
