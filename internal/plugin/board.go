package plugin

import (
	"slices"
	"time"

	"github.com/ghmeier/pr-tui/internal/ui"
)

type fetchOrigin struct {
	generation int
	sequence   int
}

func (origin fetchOrigin) olderThan(other fetchOrigin) bool {
	return origin.generation < other.generation || (origin.generation == other.generation && origin.sequence < other.sequence)
}

type boardState struct {
	spec           Board
	index          int
	tab            int
	loaded         []Row
	rows           []Row
	visible        []Row
	baselined      bool
	data           []map[string]any
	dataOrigins    []map[string]fetchOrigin
	restoredValues []map[string]bool
	fetchesStarted int
	loadGeneration int
	rowsGeneration int
	facets         []facetState
	menuCursor     int
	loadedAt       time.Time
	restoredAt     time.Time
	loadedWhole    bool
	loading        bool
	reloadAgain    bool
	owner          string
	finishedAt     time.Time
	timers         timerSeries
	cursor         int
	offset         int
	notice         string
	failure        string
	running        int
	screen         Screen
}

func (board *boardState) selected() (Row, bool) {
	if board.cursor < 0 || board.cursor >= len(board.visible) {
		return nil, false
	}
	return board.visible[board.cursor], true
}

func (board *boardState) applyFilters() {
	selected, hadSelection := board.selected()
	followsTail := board.spec.Tail && (!hadSelection || board.cursor == len(board.visible)-1)
	board.visible = nil
	for _, row := range board.rows {
		if board.matches(row) {
			board.visible = append(board.visible, row)
		}
	}
	if followsTail && len(board.visible) > 0 {
		board.cursor = len(board.visible) - 1
		return
	}
	if !hadSelection {
		return
	}
	for index, row := range board.visible {
		if row.Key() == selected.Key() {
			board.cursor = index
			return
		}
	}
}

func (board *boardState) matches(row Row) bool {
	for _, state := range board.facets {
		if !state.matches(row) {
			return false
		}
	}
	return true
}

func (board *boardState) selection() (Selection, bool) {
	row, hasSelection := board.selected()
	if !hasSelection {
		return Selection{}, false
	}
	return board.selectionOf(row), true
}

func (board *boardState) selectionOf(row Row) Selection {
	loaded := map[string]any{}
	for index, column := range board.spec.Columns {
		if value, found := board.data[index][row.Key()]; found {
			loaded[column.Header] = value
		}
	}
	return Selection{
		Row:  row,
		Data: func(header string) any { return loaded[header] },
		cell: func(header string) []ui.Segment {
			for columnIndex, column := range board.spec.Columns {
				if column.Header == header {
					return joinedCell(board.spec.Columns, columnIndex, row, func(joinedIndex int) any {
						return loaded[board.spec.Columns[joinedIndex].Header]
					})
				}
			}
			return nil
		},
		boardIndex: board.index,
		latest: func() (Selection, bool) {
			current, found := board.rowWithKey(row.Key())
			if !found {
				return Selection{}, false
			}
			return board.selectionOf(current), true
		},
		actions: board.spec.Actions,
	}
}

func (board *boardState) reportFailure(notice string) {
	board.notice = notice
	board.failure = notice
}

func (board *boardState) clearNotice() {
	if board.running == 0 && board.notice != writingNotice {
		board.notice = ""
	}
}

func (board *boardState) reportFinished(notice string) {
	if board.running == 0 && (board.failure == "" || board.notice != board.failure) {
		board.notice = notice
	}
}

func (board *boardState) rowsChanged() {
	board.arrange()
	for facet := range board.facets {
		board.facets[facet].refreshOptionsFromRows(board.rows)
	}
	board.menuCursor = max(0, min(board.menuCursor, optionCount(board.facets)-1))
	board.applyFilters()
}

func (board *boardState) forgetData(key string) {
	for column, values := range board.data {
		delete(values, key)
		delete(board.dataOrigins[column], key)
		delete(board.restoredValues[column], key)
	}
}

func (board *boardState) rowWithKey(key string) (Row, bool) {
	for _, row := range board.rows {
		if row.Key() == key {
			return row, true
		}
	}
	return nil, false
}

func (board *boardState) drawnColumns() []Column {
	return slices.DeleteFunc(slices.Clone(board.spec.Columns), func(column Column) bool { return column.Within != "" })
}

func joinedCell(columns []Column, columnIndex int, row Row, valueOf func(columnIndex int) any) []ui.Segment {
	cell := columns[columnIndex].Cell(row, valueOf(columnIndex))
	for joinedIndex, joined := range columns {
		if joined.Within != columns[columnIndex].Header {
			continue
		}
		extra := joined.Cell(row, valueOf(joinedIndex))
		if len(cell) > 0 && len(extra) > 0 {
			cell = append(cell[:len(cell):len(cell)], ui.Segment{Text: " "})
		}
		cell = append(cell[:len(cell):len(cell)], extra...)
	}
	return cell
}

func (board *boardState) cells() [][][]ui.Segment {
	cells := make([][][]ui.Segment, len(board.visible))
	for rowIndex, row := range board.visible {
		for columnIndex, column := range board.spec.Columns {
			if column.Within != "" {
				continue
			}
			cells[rowIndex] = append(cells[rowIndex], joinedCell(board.spec.Columns, columnIndex, row, func(joinedIndex int) any {
				return board.data[joinedIndex][row.Key()]
			}))
		}
	}
	return cells
}

func (board *boardState) rowHeights(width int) []int {
	columns := board.drawnColumns()
	if !slices.ContainsFunc(columns, func(column Column) bool { return column.Wrap }) {
		heights := make([]int, len(board.visible))
		for index := range heights {
			heights[index] = 1
		}
		return heights
	}
	cells := board.cells()
	return rowHeights(columns, cells, columnWidths(columns, cells, width))
}

func (board *boardState) table(width, selected, offset, rowCount int) string {
	return renderTable(board.drawnColumns(), board.cells(), width, selected, offset, rowCount)
}
