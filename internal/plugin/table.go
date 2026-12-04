package plugin

import (
	"strings"

	"github.com/charmbracelet/lipgloss"
	"github.com/charmbracelet/x/ansi"

	"github.com/ghmeier/pr-tui/internal/ui"
)

const (
	columnGap            = "  "
	minimumFlexibleWidth = 20
)

// columnWidths is how wide each column is drawn: as wide as its header and widest cell, up to
// its MaxWidth, with the flexible column giving up room so that the table fits the width.
func columnWidths(columns []Column, rows [][][]ui.Segment, width int) []int {
	widths := make([]int, len(columns))
	flexibleColumn := -1
	for index, column := range columns {
		widths[index] = lipgloss.Width(column.Header)
		if column.Flexible || column.Wrap {
			flexibleColumn = index
		}
	}
	for _, row := range rows {
		for index, cell := range row {
			widths[index] = max(widths[index], lipgloss.Width(ui.PlainText(cell)))
		}
	}
	for index, column := range columns {
		if column.MaxWidth > 0 {
			widths[index] = min(widths[index], column.MaxWidth)
		}
	}
	if flexibleColumn >= 0 {
		widthOfOtherColumns := len(columnGap) * (len(widths) - 1)
		for index, columnWidth := range widths {
			if index != flexibleColumn {
				widthOfOtherColumns += columnWidth
			}
		}
		widths[flexibleColumn] = max(minimumFlexibleWidth, min(widths[flexibleColumn], width-widthOfOtherColumns))
	}
	return widths
}

// columnAt finds the column drawn at a horizontal position of the table. The gaps between
// columns and anything past the last column belong to no column.
func columnAt(widths []int, x int) (int, bool) {
	start := 0
	for index, columnWidth := range widths {
		if x >= start && x < start+columnWidth {
			return index, true
		}
		start += columnWidth + len(columnGap)
	}
	return 0, false
}

// wrappedLines is the styled lines of a column's cell: the cell broken between words to the width
// on as many lines as it needs when the column wraps, and the cell as one line when it does not.
// A word wider than the column is broken inside the word.
func wrappedLines(column Column, cell []ui.Segment, width int) []string {
	styled := ui.StyledText(cell)
	if !column.Wrap {
		return []string{styled}
	}
	return strings.Split(ansi.Wrap(styled, width, ""), "\n")
}

// rowHeights is how many lines each row takes: as many as its tallest wrapped cell, or one when
// the table has no wrapping column.
func rowHeights(columns []Column, rows [][][]ui.Segment, widths []int) []int {
	heights := make([]int, len(rows))
	for rowIndex, row := range rows {
		heights[rowIndex] = 1
		for index, column := range columns {
			if column.Wrap {
				heights[rowIndex] = max(heights[rowIndex], len(wrappedLines(column, row[index], widths[index])))
			}
		}
	}
	return heights
}

// offsetShowingRow is the first row to draw so that the row at cursor is drawn whole within the
// lines available, scrolling no further than that from the offset it is given. A row taller than
// the lines available is drawn from its top.
func offsetShowingRow(heights []int, cursor, offset, lineCount int) int {
	offset = min(offset, cursor)
	linesFromOffset := 0
	for _, height := range heights[offset : cursor+1] {
		linesFromOffset += height
	}
	for offset < cursor && linesFromOffset > lineCount {
		linesFromOffset -= heights[offset]
		offset++
	}
	return offset
}

// rowAtLine finds the row drawn at a line of the table below its header, counting from the row at
// offset.
func rowAtLine(heights []int, offset, line int) (int, bool) {
	for rowIndex := offset; rowIndex < len(heights); rowIndex++ {
		if line < heights[rowIndex] {
			return rowIndex, true
		}
		line -= heights[rowIndex]
	}
	return 0, false
}

// renderTable draws the header and the whole rows from offset that fit in lineCount lines. A row
// taller than lineCount is drawn cut to it. Pass selected = -1 to draw no cursor. The columns
// supply the headers, the widest each may be drawn, which one shrinks to fit the width, and which
// ones wrap.
func renderTable(columns []Column, rows [][][]ui.Segment, width, selected, offset, lineCount int) string {
	widths := columnWidths(columns, rows, width)
	heights := rowHeights(columns, rows, widths)

	headerCells := make([]string, len(columns))
	for index, column := range columns {
		headerCells[index] = ui.Fit(column.Header, widths[index])
	}
	lines := []string{ui.BoldStyle.Render(ansi.Truncate(strings.Join(headerCells, columnGap), width, "…"))}

	linesLeft := max(lineCount, 0)
	for rowIndex := offset; rowIndex < len(rows) && linesLeft > 0; rowIndex++ {
		if heights[rowIndex] > linesLeft && rowIndex > offset {
			break
		}
		rowLines := renderRow(columns, rows[rowIndex], widths, heights[rowIndex], width, rowIndex == selected)
		rowLines = rowLines[:min(len(rowLines), linesLeft)]
		lines = append(lines, rowLines...)
		linesLeft -= len(rowLines)
	}
	return strings.Join(lines, "\n")
}

// renderRow draws a row as height lines. The cells that do not wrap sit on the first line.
func renderRow(columns []Column, row [][]ui.Segment, widths []int, height, width int, selected bool) []string {
	wrapped := make([][]string, len(columns))
	for index, column := range columns {
		wrapped[index] = wrappedLines(column, row[index], widths[index])
	}
	rowLines := make([]string, height)
	for lineIndex := range rowLines {
		cells := make([]string, len(columns))
		for index := range columns {
			var cell string
			if lineIndex < len(wrapped[index]) {
				cell = wrapped[index][lineIndex]
			}
			if selected {
				cell = ansi.Strip(cell)
			}
			cells[index] = ui.Fit(cell, widths[index])
		}
		rowLines[lineIndex] = ansi.Truncate(strings.Join(cells, columnGap), width, "…")
		if selected {
			rowLines[lineIndex] = ui.SelectedStyle.Render(rowLines[lineIndex])
		}
	}
	return rowLines
}
