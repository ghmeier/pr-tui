package plugin

import (
	tea "github.com/charmbracelet/bubbletea"

	"github.com/ghmeier/pr-tui/internal/ui"
)

type cellClick struct {
	board  int
	rowKey string
	column int
}

func (m *Model) handleMouse(event tea.MouseMsg) tea.Cmd {
	if m.mode != boardMode {
		return nil
	}
	if target, found := m.paneAt(event.X, event.Y); found && m.boards[target.board].screen != nil {
		return m.handleScreenPaneMouse(target, event)
	}
	switch step := ui.WheelStep(event); {
	case step != 0:
		m.scrollPaneAt(event.X, event.Y, step)
	case event.Button == tea.MouseButtonLeft && event.Action == tea.MouseActionPress:
		return m.handleClick(event.X, event.Y)
	}
	return nil
}

func (m *Model) handleScreenPaneMouse(target pane, event tea.MouseMsg) tea.Cmd {
	if event.Button == tea.MouseButtonLeft && event.Action == tea.MouseActionPress {
		m.focus(target.board)
	}
	if event.Y < target.screenLine() {
		return nil
	}
	event.X -= target.x
	event.Y -= target.screenLine()
	return m.updatePaneScreen(target.board, event)
}

func (m *Model) scrollPaneAt(x, y, step int) {
	panes := m.panesOf(m.currentTab())
	target, found := m.paneAt(x, y)
	if !found && len(panes) == 1 {
		target, found = panes[0], true
	}
	if found {
		m.boards[target.board].cursor += step
	}
}

func (m *Model) handleClick(x, y int) tea.Cmd {
	clicked, found := m.paneAt(x, y)
	if !found {
		return nil
	}
	m.focus(clicked.board)
	board := m.boards[clicked.board]
	rowOnScreen := y - clicked.headerLine() - 1
	if rowOnScreen < 0 || rowOnScreen >= clicked.tableRows() {
		return nil
	}
	columns := board.drawnColumns()
	cells := board.cells()
	widths := columnWidths(columns, cells, clicked.width)
	rowIndex, found := rowAtLine(rowHeights(columns, cells, widths), board.offset, rowOnScreen)
	if !found {
		return nil
	}
	column, found := columnAt(widths, x-clicked.x)
	if !found {
		return nil
	}
	board.cursor = rowIndex

	row := board.visible[rowIndex]
	if !m.clicks.Press(cellClick{board: clicked.board, rowKey: row.Key(), column: column}) {
		return nil
	}
	text := ui.PlainText(cells[rowIndex][column])
	if text == "" {
		return nil
	}
	return m.copyToClipboard(clicked.board, text, copiedNotice(text), nil)
}
