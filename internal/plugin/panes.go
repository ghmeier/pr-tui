package plugin

import (
	"strings"

	"github.com/charmbracelet/lipgloss"
	"github.com/charmbracelet/x/ansi"

	"github.com/ghmeier/pr-tui/internal/ui"
)

const (
	minimumPaneWidth = 60
	paneSeparator    = "│"
	linesBelowPanes  = 2
)

type pane struct {
	board         int
	x, y          int
	width, height int
	titled        bool
}

func (shown pane) headerLine() int {
	if shown.titled {
		return shown.y + 2
	}
	return shown.y
}

func (shown pane) tableRows() int {
	return max(shown.y+shown.height-shown.headerLine()-1, 1)
}

func (shown pane) screenLine() int {
	if shown.titled {
		return shown.y + 1
	}
	return shown.y
}

func (shown pane) screenRows() int {
	return max(shown.y+shown.height-shown.screenLine(), 1)
}

func (shown pane) contains(x, y int) bool {
	return x >= shown.x && x < shown.x+shown.width && y >= shown.y && y < shown.y+shown.height
}

func (m *Model) aboveLines(tabIndex int) []string {
	var lines []string
	if len(m.tabs) > 1 {
		lines = append(lines, ansi.Truncate(m.tabBar(), m.width, "…"))
	}
	boards := m.tabs[tabIndex].boards
	if len(boards) == 1 && m.boards[boards[0]].spec.Screen == nil {
		lines = append(lines, strings.Split(facetSummary(m.boards[boards[0]].facets), "\n")...)
	}
	if m.mode == filterMode && tabIndex == m.currentTab() {
		room := m.height - linesBelowPanes - len(lines) - m.minimumBoardLines(tabIndex)
		lines = append(lines, strings.Split(filterMenu(m.current().facets, m.current().menuCursor, room), "\n")...)
	}
	if m.menuOpen() && len(m.screens) == 0 && tabIndex == m.currentTab() {
		lines = append(lines, strings.Split(m.menuView(), "\n")...)
	}
	return lines
}

func (m *Model) gridShape(boards int) (columns, gridRows int) {
	columns = min(boards, max(1, m.width/minimumPaneWidth))
	return columns, (boards + columns - 1) / columns
}

func (m *Model) minimumBoardLines(tabIndex int) int {
	boards := len(m.tabs[tabIndex].boards)
	_, gridRows := m.gridShape(boards)
	linesPerPane := 2
	if boards > 1 {
		linesPerPane += 2
	}
	return gridRows * linesPerPane
}

func (m *Model) panesOf(tabIndex int) []pane {
	boards := m.tabs[tabIndex].boards
	top := len(m.aboveLines(tabIndex))
	available := max(m.height-top-linesBelowPanes, 1)
	columns, gridRows := m.gridShape(len(boards))

	var panes []pane
	y := top
	for gridRow := range gridRows {
		first := gridRow * columns
		inRow := min(columns, len(boards)-first)
		height := available / gridRows
		if gridRow == gridRows-1 {
			height = available - height*(gridRows-1)
		}
		usable := m.width - (inRow - 1)
		totalWeight := 0
		for _, board := range boards[first : first+inRow] {
			totalWeight += m.weightOf(board)
		}
		x := 0
		remaining := usable
		for position := range inRow {
			board := boards[first+position]
			paneWidth := remaining
			if position < inRow-1 {
				paneWidth = usable * m.weightOf(board) / totalWeight
			}
			remaining -= paneWidth
			panes = append(panes, pane{board: board, x: x, y: y, width: paneWidth, height: height, titled: len(boards) > 1})
			x += paneWidth + lipgloss.Width(paneSeparator)
		}
		y += height
	}
	return panes
}

func (m *Model) weightOf(boardIndex int) int {
	return max(m.boards[boardIndex].spec.Weight, 1)
}

func (m *Model) paneOf(boardIndex int) pane {
	for _, candidate := range m.panesOf(m.boards[boardIndex].tab) {
		if candidate.board == boardIndex {
			return candidate
		}
	}
	return pane{}
}

func (m *Model) paneAt(x, y int) (pane, bool) {
	for _, candidate := range m.panesOf(m.currentTab()) {
		if candidate.contains(x, y) {
			return candidate, true
		}
	}
	return pane{}, false
}

func (m *Model) paneTitle(shown pane) string {
	title := ansi.Truncate(m.boards[shown.board].spec.Title, shown.width, "…")
	if shown.board == m.active {
		return ui.SelectedStyle.Render(title)
	}
	return ui.DimStyle.Bold(true).Render(title)
}

func (m *Model) renderPane(shown pane) []string {
	board := m.boards[shown.board]
	var lines []string
	if shown.titled {
		lines = append(lines, m.paneTitle(shown))
		if board.spec.Screen == nil {
			lines = append(lines, ansi.Truncate(facetSummary(board.facets), shown.width, "…"))
		}
	}
	if board.spec.Screen != nil {
		var drawing string
		if board.screen != nil {
			drawing = board.screen.View(shown.width, shown.screenRows())
		}
		lines = append(lines, fitLines(drawing, shown.width, shown.screenRows())...)
	} else {
		selected := -1
		if shown.board == m.active {
			selected = board.cursor
		}
		lines = append(lines, strings.Split(board.table(shown.width, selected, board.offset, shown.tableRows()), "\n")...)
	}
	for len(lines) < shown.height {
		lines = append(lines, "")
	}
	return lines
}

func (m *Model) renderPanes(panes []pane) []string {
	var lines []string
	for start := 0; start < len(panes); {
		end := start + 1
		for end < len(panes) && panes[end].y == panes[start].y {
			end++
		}
		row := panes[start:end]
		if len(row) == 1 {
			lines = append(lines, m.renderPane(row[0])...)
		} else {
			columns := make([][]string, len(row))
			for index, shown := range row {
				columns[index] = m.renderPane(shown)
			}
			for line := range row[0].height {
				cells := make([]string, len(row))
				for index, shown := range row {
					cells[index] = padToWidth(columns[index][line], shown.width)
				}
				lines = append(lines, strings.Join(cells, paneSeparator))
			}
		}
		start = end
	}
	return lines
}

func padToWidth(line string, width int) string {
	return line + strings.Repeat(" ", max(width-lipgloss.Width(line), 0))
}
