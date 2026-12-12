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

func wrappedLines(column Column, cell []ui.Segment, width int) []string {
	styled := ui.StyledText(cell)
	if !column.Wrap {
		return []string{styled}
	}
	return strings.Split(ansi.Wrap(styled, width, ""), "\n")
}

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

func rowAtLine(heights []int, offset, line int) (int, bool) {
	for rowIndex := offset; rowIndex < len(heights); rowIndex++ {
		if line < heights[rowIndex] {
			return rowIndex, true
		}
		line -= heights[rowIndex]
	}
	return 0, false
}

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
