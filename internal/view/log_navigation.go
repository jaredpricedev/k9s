// SPDX-License-Identifier: Apache-2.0
// Modified for k9+; see NOTICE.

package view

import (
	"github.com/derailed/k9s/internal/logstream"
	"github.com/derailed/tcell/v2"
)

// Jump within the presented, already filtered rows. Capture may have advanced
// since the last paint. Freezing the rendered snapshot keeps the chosen ID in
// scope without suspending the collector or changing a history page.
func (w *logWorkbench) jumpWarning(reverse bool) {
	if reason := w.warningAvailability(); reason != "" {
		if w.owner != nil {
			w.owner.app.Flash().Info(reason)
		}
		return
	}
	row, _ := w.table.GetSelection()
	row = max(row, 1)
	direction := 1
	if reverse {
		direction = -1
	}
	n := len(w.rows)
	for step := 1; step <= n; step++ {
		idx := (row - 1 + direction*step + n) % n
		entry := &w.rows[idx]
		if entry.Marker != nil || logstream.Severity(entry.Level) < logstream.Severity("warn") {
			continue
		}
		live := !w.frozenSet && w.mode != modeHistory
		w.freeze()
		w.selected = entry.ID
		w.table.Select(idx+1, 0)
		if live {
			w.renderFrame(true)
		}
		return
	}
}

func (w *logWorkbench) warningAvailability() string {
	if !w.entryMode() {
		return "Open the log entry table first"
	}
	for i := range w.rows {
		if w.rows[i].Marker == nil && logstream.Severity(w.rows[i].Level) >= logstream.Severity("warn") {
			return ""
		}
	}
	return "No warning or error levels detected in the displayed entries"
}

func (w *logWorkbench) logNavigationKey(key tcell.Key) bool {
	if key != tcell.KeyF3 && key != tcell.KeyF5 {
		return false
	}
	w.jumpWarning(key == tcell.KeyF5)
	return true
}
