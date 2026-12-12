package plugin

import (
	"slices"
	"time"

	"github.com/ghmeier/pr-tui/internal/ui"
)

// fetchOrigin says which fetch a column value came from: the generation of the load whose rows it
// was fetched for, and the position of the fetch among all those the board started.
type fetchOrigin struct {
	generation int
	sequence   int
}

// olderThan is whether a fetch with this origin started before the other one, or was made for an
// older load.
func (origin fetchOrigin) olderThan(other fetchOrigin) bool {
	return origin.generation < other.generation || (origin.generation == other.generation && origin.sequence < other.sequence)
}

// boardState is a registered board and everything the host keeps about it while it is shown.
type boardState struct {
	spec Board
	// index is the board's position among the host's boards, which messages from background
	// work carry back to find it.
	index int
	// tab is the position of the board's tab among the host's tabs.
	tab int
	// loaded are the rows in the order the load and later reloads gave them. rows are the same
	// rows in the order shown, and visible are the ones the filters let through.
	loaded  []Row
	rows    []Row
	visible []Row
	// baselined is true once a load has succeeded, so that later loads have rows to compare with.
	baselined bool
	// data holds, for each column, the values its fetches delivered, by row key.
	data []map[string]any
	// dataOrigins holds which fetch each value in data came from, so that a value from an older
	// load, or from an earlier fetch of the same load, never replaces a newer one.
	dataOrigins []map[string]fetchOrigin
	// restoredValues holds, for each column, the keys whose value in data was restored from the
	// last session and not yet fetched, so that the first fetched value for a key is a baseline.
	restoredValues []map[string]bool
	// fetchesStarted counts the column fetches started, which orders the fetches of one load and
	// of the row reloads that follow it.
	fetchesStarted int
	// loadGeneration counts the loads started. rowsGeneration is the generation of the load
	// whose rows are shown.
	loadGeneration int
	rowsGeneration int
	facets         []facetState
	menuCursor     int
	loadedAt       time.Time
	// restoredAt is when the rows restored from the last session were loaded, or zero when none
	// were restored. It matters only until the first load lands.
	restoredAt time.Time
	// loadedWhole is true while the rows shown came from a load that did not fail. A board that
	// shows the rows of a partial load is not saved, so that they are not restored as the whole.
	loadedWhole bool
	// loading is true from the start of a load until the newest load's result arrives, so that
	// a timer never starts a second load alongside it.
	loading bool
	// reloadAgain is true when a load was asked for while one was running, so that one more starts
	// when it finishes and the board does not end up showing data older than the request.
	reloadAgain bool
	// owner is the name of the plugin that registered the board.
	owner string
	// finishedAt is when the newest load's result last arrived, whether or not it succeeded.
	finishedAt time.Time
	// timers numbers the refresh timers of this board.
	timers timerSeries
	cursor int
	offset int
	notice string
	// failure is the text of the last notice that reported a failure. A success does not clear
	// a notice that still says so, because the failure has not been read yet.
	failure string
	// running counts the commands of effects that have started and not yet finished.
	running int
	// screen is what draws the board's pane, for a board whose spec has a Screen. It is made the
	// first time the board's tab is shown, and nil until then.
	screen Screen
}

func (board *boardState) selected() (Row, bool) {
	if board.cursor < 0 || board.cursor >= len(board.visible) {
		return nil, false
	}
	return board.visible[board.cursor], true
}

// applyFilters recomputes the visible rows and keeps the cursor on the same row. On a tail board
// a cursor that was on the last row, or that had no row yet, goes to the new last row instead.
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

// selection copies the selected row's loaded values, because an action's command reads them
// on a background goroutine while column results keep arriving on the update loop.
func (board *boardState) selection() (Selection, bool) {
	row, hasSelection := board.selected()
	if !hasSelection {
		return Selection{}, false
	}
	return board.selectionOf(row), true
}

// selectionOf is the selection for any row of the board, with its loaded values copied.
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

// reportFailure shows a failure notice that later successes leave in place until a load or a
// new effect replaces it.
func (board *boardState) reportFailure(notice string) {
	board.notice = notice
	board.failure = notice
}

// clearNotice removes the notice, unless it says that something is still going on: a command that
// is running, or the editor that is open. Its owner is the one to replace it when that ends.
func (board *boardState) clearNotice() {
	if board.running == 0 && board.notice != writingNotice {
		board.notice = ""
	}
}

// reportFinished replaces the notice once no command is running, unless it still shows a
// failure that has not been read.
func (board *boardState) reportFinished(notice string) {
	if board.running == 0 && (board.failure == "" || board.notice != board.failure) {
		board.notice = notice
	}
}

// rowsChanged rebuilds what is derived from the loaded rows: their order, the facet options, and
// the visible rows.
func (board *boardState) rowsChanged() {
	board.arrange()
	for facet := range board.facets {
		board.facets[facet].refreshOptionsFromRows(board.rows)
	}
	board.menuCursor = max(0, min(board.menuCursor, optionCount(board.facets)-1))
	board.applyFilters()
}

// forgetData drops the column values held for a row.
func (board *boardState) forgetData(key string) {
	for column, values := range board.data {
		delete(values, key)
		delete(board.dataOrigins[column], key)
		delete(board.restoredValues[column], key)
	}
}

// rowWithKey finds a loaded row, whether or not the filters show it.
func (board *boardState) rowWithKey(key string) (Row, bool) {
	for _, row := range board.rows {
		if row.Key() == key {
			return row, true
		}
	}
	return nil, false
}

// drawnColumns are the columns that have a place in the table of their own, which leaves out the
// ones drawn within another column.
func (board *boardState) drawnColumns() []Column {
	return slices.DeleteFunc(slices.Clone(board.spec.Columns), func(column Column) bool { return column.Within != "" })
}

// joinedCell draws the column's cell for the row, then the cells of the columns drawn within it
// in the order they were added, each after a space when both sides have content. The table and
// a selection both draw through it, so a screen shows exactly what the table does.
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

// cells draws the visible rows, one cell for each of the drawn columns.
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

// rowHeights is how many lines each visible row takes. Only a wrapping column makes a row taller,
// so a board without one skips building its cells, which the host does for every board on every
// update.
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
