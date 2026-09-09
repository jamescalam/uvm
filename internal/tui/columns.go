package tui

import (
	"strings"

	"github.com/charmbracelet/lipgloss"
)

// column describes one table column. Exactly one column per table has
// width 0 and soaks up whatever space the fixed columns leave over.
type column struct {
	title string
	width int  // 0 = flexible
	right bool // right-align (numbers)
	prio  int  // >0: may be dropped when narrow, lowest first; 0 = never
	raw   bool // cell arrives pre-styled and exactly `width` wide (bars)
	idx   int  // position in the caller's cell slice (set by fitColumns)
}

const colGap = 2

// fitColumns decides which columns fit in innerW, dropping the lowest
// priority ones until the flexible column keeps at least minFlex cells, and
// sizes the flexible column to the remainder.
func fitColumns(cols []column, innerW, minFlex int) []column {
	visible := make([]column, len(cols))
	for i, c := range cols {
		c.idx = i
		visible[i] = c
	}
	for {
		fixed := colGap * (len(visible) - 1)
		for _, c := range visible {
			fixed += c.width
		}
		if fixed+minFlex <= innerW {
			break
		}
		drop := -1
		for i, c := range visible {
			if c.prio > 0 && (drop < 0 || c.prio < visible[drop].prio) {
				drop = i
			}
		}
		if drop < 0 {
			break
		}
		visible = append(visible[:drop], visible[drop+1:]...)
	}
	fixed := colGap * (len(visible) - 1)
	for _, c := range visible {
		fixed += c.width
	}
	for i := range visible {
		if visible[i].width == 0 {
			visible[i].width = max(innerW-fixed, 1)
		}
	}
	return visible
}

// headerRow renders the column titles.
func headerRow(cols []column) string {
	cells := make([]string, 0, len(cols))
	for _, c := range cols {
		cells = append(cells, fit(c.title, c.width, c.right))
	}
	return headStyle.Render(strings.Join(cells, strings.Repeat(" ", colGap)))
}

// row renders one line: cells are looked up by the column's original index
// and each is styled independently. Pass nil styles for plain output (the
// selected row is rendered plain and then filled as one block).
func row(cols []column, cells []string, styles []lipgloss.Style) string {
	parts := make([]string, 0, len(cols))
	for _, c := range cols {
		cell := ""
		if c.idx < len(cells) {
			cell = cells[c.idx]
		}
		if c.raw && styles != nil {
			parts = append(parts, cell)
			continue
		}
		if c.raw { // plain rendering (selected row): reserve the cell's width
			cell = ""
		}
		cell = fit(cell, c.width, c.right)
		if styles != nil && c.idx < len(styles) {
			cell = styles[c.idx].Render(cell)
		}
		parts = append(parts, cell)
	}
	return strings.Join(parts, strings.Repeat(" ", colGap))
}

// fit truncates/pads s to exactly w display cells.
func fit(s string, w int, right bool) string {
	s = truncate(s, w)
	pad := w - lipgloss.Width(s)
	if pad <= 0 {
		return s
	}
	if right {
		return strings.Repeat(" ", pad) + s
	}
	return s + strings.Repeat(" ", pad)
}

// bar renders a proportional block bar of width w.
func bar(frac float64, w int) string {
	if w <= 0 {
		return ""
	}
	n := int(frac*float64(w) + 0.5)
	if frac > 0 && n < 1 {
		n = 1
	}
	n = min(n, w)
	return barStyle.Render(strings.Repeat("█", n)) + barDimStyle.Render(strings.Repeat("░", w-n))
}
