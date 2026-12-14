// SPDX-License-Identifier: Apache-2.0
// Modified for k9+; see NOTICE.

package ui

import (
	"github.com/derailed/k9s/internal/model1"
	"github.com/derailed/tcell/v2"
	"github.com/derailed/tview"
)

// tview uses the presence of selectable cells to navigate (including at
// nonzero columns after a mouse click or End). Keep its absolute coordinates
// but share one empty cell outside the window. Only the viewport, a few
// neighboring rows and one explicit offscreen read need formatted cells.
type rowWindow struct {
	table             *Table
	rows, source      *model1.TableData
	pads              MaxyPad
	columns           []int
	empty             tview.TableCell
	loaded            map[int]bool
	dim               map[int]bool
	first, end, extra int
	order             []nameKey
	ascending         bool
}

const (
	rowBuffer       = 3
	windowThreshold = 128
)

// Measure all rows, including offscreen values that can change the layout.
// Ignore columns excluded by the current mode. Within a snapshot the last
// value in each column has already contributed to the maximum, so repeated
// statuses, glyphs and zeroes need no further escaping or measurement.
func (t *Table) measureColumns(data *model1.TableData) MaxyPad {
	pads := make(MaxyPad, data.HeaderCount())
	sortName, literal := t.getSortCol().Name, t.getLiteralFields()
	if !t.explorer.enabled || data.RowCount() <= windowThreshold {
		computeMaxColumns(pads, sortName, data, literal)
		return pads
	}
	t.columnWidths = nil // drop the previous viewport's column restrictions
	header := data.Header()
	cols := t.visibleColumns(header)
	last := make([]string, len(header))
	for _, c := range cols {
		pads[c] = displayWidth(header[c].Name)
		if header[c].Name == sortName {
			pads[c] += 2
		}
	}
	data.RowsRange(func(i int, re model1.RowEvent) bool {
		for _, c := range cols {
			if c >= len(re.Row.Fields) {
				break
			}
			field := re.Row.Fields[c]
			if i > 0 && field == last[c] {
				continue
			}
			last[c] = field
			if literal {
				field = escapeTableField(field)
			}
			pads[c] = max(pads[c], displayWidth(field)+1)
		}
		return true
	})
	return pads
}

// startRows always invalidates formatted cells on a new snapshot. The grid
// of placeholder pointers can survive row changes, sorting and filtering.
func (t *Table) startRows(rows, source *model1.TableData, columns []int, pads MaxyPad) {
	n := rows.RowCount()
	if !t.explorer.enabled || n <= windowThreshold || len(columns) == 0 {
		t.Clear()
		return
	}
	w := t.window
	if w == nil || len(columns) != t.GetColumnCount() || n*2 < t.GetRowCount()-1 {
		t.Clear()
		w = &rowWindow{table: t, loaded: make(map[int]bool)}
		t.window = w
	} else {
		for row := range w.loaded {
			w.release(row)
		}
	}
	w.rows, w.source, w.pads, w.columns = rows, source, pads, columns
	w.first, w.end, w.extra = 0, 0, 0
	w.dim = nil

	for t.GetRowCount() > n+1 {
		t.RemoveRow(t.GetRowCount() - 1)
	}
	// Allocate the outer slice once, then fill each row left to right.
	first := max(1, t.GetRowCount())
	if first <= n {
		t.SetCell(n, 0, &w.empty)
		for row := first; row <= n; row++ {
			for col := range columns {
				t.SetCell(row, col, &w.empty)
			}
		}
	}
}

func (w *rowWindow) release(row int) {
	for col := range w.columns {
		w.table.SetCell(row, col, &w.empty)
	}
	delete(w.loaded, row)
}

func (w *rowWindow) display(first, end int) {
	w.first, w.end = max(1, first-rowBuffer), min(w.rows.RowCount()+1, end+rowBuffer)
	w.extra = 0
	for row := range w.loaded {
		if row < w.first || row >= w.end {
			w.release(row)
		}
	}
	for row := w.first; row < w.end; row++ {
		w.load(row)
	}
}

func (w *rowWindow) load(row int) {
	if w.loaded[row] {
		return
	}
	re, ok := w.rows.RowAt(row - 1)
	if !ok {
		return
	}
	if row < w.first || row >= w.end {
		if w.extra != 0 {
			w.release(w.extra)
		}
		w.extra = row
	}
	original, ok := w.source.FindRow(re.Row.ID)
	if !ok {
		return
	}
	w.table.buildRow(row, re, original, w.rows.Header(), w.pads, w.columns)
	w.loaded[row] = true
	if w.dim[row] {
		for col := range w.columns {
			w.table.GetCell(row, col).SetAttributes(tcell.AttrDim)
		}
	}
}

// Clear also discards the detached snapshot behind any lazy cells.
func (s *SelectTable) Clear() *tview.Table {
	s.window = nil
	return s.Table.Clear()
}

// GetCell supports commands that inspect a row immediately after Select,
// before the next frame. A range of offscreen reads cannot fill the grid.
func (s *SelectTable) GetCell(row, col int) *tview.TableCell {
	if w := s.window; w != nil && row > 0 && row < s.GetRowCount() && col >= 0 && col < len(w.columns) {
		w.load(row)
		cell := s.Table.GetCell(row, col)
		if cell == &w.empty {
			return &tview.TableCell{}
		}
		return cell
	}
	return s.Table.GetCell(row, col)
}

func (w *rowWindow) displayOffset() {
	offset, _ := w.table.GetOffset()
	_, _, _, height := w.table.GetInnerRect()
	offset = max(0, min(offset, w.table.GetRowCount()-height))
	w.display(offset+1, offset+height)
}

type nameKey struct{ id, name string }

// NAME is a natural string sort with the resource ID as the tie breaker.
// Retain only these keys, never the old snapshot. Compare every position:
// even a single changed key or reordered row requires the normal sorter.
func (w *rowWindow) sortRows(sc model1.SortColumn) {
	column, index := w.rows.HeadCol(sc.Name, true)
	if sc.Name != "NAME" || index < 0 || column.Time || column.MX || column.Capacity {
		w.order = nil
		w.rows.Sort(sc)
		return
	}
	n := w.rows.RowCount()
	if len(w.order) == n && sc.ASC == w.ascending {
		same := true
		w.rows.RowsRange(func(i int, re model1.RowEvent) bool {
			same = w.order[i] == (nameKey{re.Row.ID, re.Row.Fields[index]})
			return same
		})
		if same {
			return
		}
	}
	w.rows.Sort(sc)
	w.ascending = sc.ASC
	if cap(w.order) < n {
		w.order = make([]nameKey, n)
	} else {
		if n < len(w.order) {
			clear(w.order[n:])
		}
		w.order = w.order[:n]
	}
	w.rows.RowsRange(func(i int, re model1.RowEvent) bool {
		w.order[i] = nameKey{re.Row.ID, re.Row.Fields[index]}
		return true
	})
}
