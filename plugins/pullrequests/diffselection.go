package pullrequests

import (
	"strings"

	tea "github.com/charmbracelet/bubbletea"
	"github.com/charmbracelet/x/ansi"

	"github.com/ghmeier/pr-tui/internal/plugin"
	"github.com/ghmeier/pr-tui/internal/ui"
)

// The terminal's own selection spans the whole screen while prs has the mouse.
type dragSelection struct {
	ui.LineSelection
	onOldSide bool
}

func (screen *diffScreen) handleMouse(event tea.MouseMsg) (plugin.Screen, tea.Cmd) {
	switch step := ui.WheelStep(event); {
	case step < 0:
		return screen.handleKey("up")
	case step > 0:
		return screen.handleKey("down")
	case event.Button == tea.MouseButtonLeft && event.Action == tea.MouseActionPress:
		return screen, screen.pressAt(event.X, event.Y)
	case event.Button == tea.MouseButtonLeft && event.Action == tea.MouseActionMotion:
		screen.dragTo(event.Y)
	case event.Action == tea.MouseActionRelease:
		return screen, screen.release()
	}
	return screen, nil
}

func (screen *diffScreen) bodyRow(y int) (int, bool) {
	row := y - ui.HeaderLines
	return row, row >= 0 && row < screen.diffRows()
}

func (screen *diffScreen) pressAt(x, y int) tea.Cmd {
	bodyRow, onBody := screen.bodyRow(y)
	if !onBody || screen.loading || len(screen.files) == 0 {
		return nil
	}
	screen.drag = nil
	if x < screen.fileListWidth() {
		if file := screen.fileOffset + bodyRow; file < len(screen.files) && file != screen.fileCursor {
			screen.fileCursor = file
			screen.diffCursor, screen.diffOffset = 0, 0
		}
		return nil
	}
	row := screen.diffOffset + bodyRow
	if row >= len(screen.rows) {
		return nil
	}
	screen.diffCursor = row
	for screen.diffCursor > 0 && screen.rows[screen.diffCursor].part > 0 {
		screen.diffCursor--
	}
	onOldSide := screen.showsSplit() && x-screen.fileListWidth()-splitSeparatorWidth < splitSideWidth(screen.diffWidth())+1
	if screen.showsSplit() {
		screen.commentOnOldSide = onOldSide
	}
	screen.drag = &dragSelection{onOldSide: onOldSide}
	screen.drag.Press(row)
	if !screen.clicks.Press(row) {
		return nil
	}
	text := screen.selectedCode()
	screen.drag = nil
	return screen.copyCode(text)
}

func (screen *diffScreen) copyCode(text string) tea.Cmd {
	if text == "" {
		return nil
	}
	return screen.selection.Run(plugin.Effect{Copy: text})
}

func (screen *diffScreen) dragTo(y int) {
	if screen.drag == nil {
		return
	}
	body := ui.Body{Top: ui.HeaderLines, Rows: screen.diffRows(), First: screen.diffOffset, Count: len(screen.rows)}
	screen.drag.DragTo(body.NearestLine(y))
}

func (screen *diffScreen) release() tea.Cmd {
	if screen.drag == nil {
		return nil
	}
	if !screen.drag.Release() {
		screen.drag = nil
		return nil
	}
	return screen.copyCode(screen.selectedCode())
}

func (screen *diffScreen) selectedCode() string {
	file := screen.files[screen.fileCursor]
	var code []string
	lastLine := -1
	first, last := screen.drag.Range()
	for index := first; index <= last; index++ {
		row := screen.rows[index]
		line := row.left
		if screen.showsSplit() && !screen.drag.onOldSide {
			line = row.right
		}
		if row.isComment() || line < 0 || line == lastLine || file.lines[line].kind < contextLine {
			continue
		}
		lastLine = line
		code = append(code, codeOfSource(file.lines[line].source))
	}
	return strings.Join(code, "\n")
}

func codeOfSource(source string) string {
	if source == "" {
		return ""
	}
	return source[1:]
}

func (screen *diffScreen) highlightSelected(index int, rendered string, width int) string {
	if screen.drag == nil || !screen.drag.Covers(index) {
		return rendered
	}
	row := screen.rows[index]
	if !screen.showsSplit() || row.isComment() || (splitRow{row.left, row.right}).spansBothSides(screen.files[screen.fileCursor]) {
		return ui.Highlight(rendered, width)
	}
	sideWidth := splitSideWidth(width)
	start := 0
	if !screen.drag.onOldSide {
		start = sideWidth + splitSeparatorWidth
	}
	end := start + sideWidth
	side := ui.Highlight(ansi.Cut(rendered, start, end), sideWidth)
	return ansi.Cut(rendered, 0, start) + side + ansi.TruncateLeft(rendered, end, "")
}
