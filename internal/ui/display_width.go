// SPDX-License-Identifier: Apache-2.0
// Copyright Authors of K9s
// Modified for k9+; see NOTICE.

package ui

import (
	"fmt"
	"strings"

	"github.com/derailed/k9s/internal/config"
	"github.com/derailed/tview"
)

// A tview tag always starts with '['. Ordinary resource values need no regex
// replacement or copied string; possible tags still use tview's exact escape.
func escapeTableField(text string) string {
	if !strings.ContainsRune(text, '[') {
		return text
	}
	return tview.Escape(text)
}

// displayWidth avoids grapheme and markup parsing for ordinary table values.
// Controls, Unicode and potential tags retain tview's exact width semantics.
func displayWidth(text string) int {
	for i := range len(text) {
		if text[i] < ' ' || text[i] > '~' || text[i] == '[' {
			return tview.TaggedStringWidth(text)
		}
	}
	return len(text)
}

// ReadableTag returns a tview foreground tag value for a given skin surface.
func ReadableTag(fg, bg config.Color) string {
	color := config.ReadableForeground(fg.Color(), bg.Color())
	if color.Hex() < 0 {
		return fg.String()
	}
	return fmt.Sprintf("#%06x", color.Hex())
}
