// SPDX-License-Identifier: Apache-2.0
// Modified for k9+; see NOTICE.

package ui

import (
	"testing"

	"github.com/mattn/go-runewidth"
)

// Compare with the general grapheme path, including around both cutoffs.
func TestFitResourceNameMatchesGraphemes(t *testing.T) {
	for _, s := range []string{
		"",
		"abc",
		"checkout-payment-reconciliation-5ff96bdb65-02003",
		"0123456789[red]aaaaabbbbbcc",
		"0123456789\tabcde-00002",
		"测试-frontend-555556789-12345",
		"abcde\u0301-fghijklmnopqrstuvwxyz",
		"0123456789👩‍💻abcde-00003",
		"0123456789\x7fabcde-00002",
		"0123456789\xffabcde-00002",
	} {
		for width := 1; width <= len(s)+2; width++ {
			want := Truncate(s, width)
			if width >= 12 && runewidth.StringWidth(s) > width {
				tail := runewidth.TruncatePrefix(s, min(8, width/3), "")
				want = Truncate(s, width-runewidth.StringWidth(tail)) + tail
			}
			if got := fitResourceName(s, width); got != want {
				t.Fatalf("fitResourceName(%q, %d) = %q, want %q", s, width, got, want)
			}
		}
	}
}

func BenchmarkFitResourceName(b *testing.B) {
	for _, s := range []string{"frontend-12345", "checkout-payment-reconciliation-5ff96bdb65-02003"} {
		b.Run(s, func(b *testing.B) {
			b.ReportAllocs()
			for b.Loop() {
				fitResourceName(s, 32)
			}
		})
	}
}
