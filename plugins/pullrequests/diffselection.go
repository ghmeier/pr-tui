package pullrequests

import (
	"strings"

	tea "github.com/charmbracelet/bubbletea"
	"github.com/charmbracelet/x/ansi"

	"github.com/ghmeier/pr-tui/internal/plugin"
	"github.com/ghmeier/pr-tui/internal/ui"
)

// dragSelection is the rows of the diff that the pointer was dragged over. The terminal's own
// selection spans the whole screen while prs has the mouse, so the diff screen selects lines
// itself.
type dragSelection struct {
	ui.LineSelection
	// onOldSide is the side of a side-by-side row that the selection takes its code from.
	onOldSide bool
}

// handleMouse presses and drags select, a double click copies a line, and the wheel moves the
// line cursor.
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

// bodyRow is the row of the screen's body that a line of the terminal shows, or false for the
// header and everything below the body.
func (screen *diffScreen) bodyRow(y int) (int, bool) {
	row := y - ui.HeaderLines
	return row, row >= 0 && row < screen.diffRows()
}

// pressAt moves the cursor to the diff line that was pressed and starts a selection there, or
// shows the file that was pressed. The second press on a line in quick succession copies its code.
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

// copyCode copies the code, unless there is none.
func (screen *diffScreen) copyCode(text string) tea.Cmd {
	if text == "" {
		return nil
	}
	return screen.selection.Run(plugin.Effect{Copy: text})
}

// dragTo extends the selection to the row at the height of the pointer, which stays within the
// rows on screen because the screen does not scroll while dragging.
func (screen *diffScreen) dragTo(y int) {
	if screen.drag == nil {
		return
	}
	body := ui.Body{Top: ui.HeaderLines, Rows: screen.diffRows(), First: screen.diffOffset, Count: len(screen.rows)}
	screen.drag.DragTo(body.NearestLine(y))
}

// release ends the drag and copies the selected code, unless the pointer never left the row
// it was pressed on, which is a click.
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

// selectedCode is the code of the lines under the selected rows, without their markers and line
// numbers. A line that wraps onto several rows counts once. In the side-by-side layout only the
// chosen side's lines count.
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

// codeOfSource drops the marker that starts a line of a diff. A blank context line may have lost
// its marker, so the source can be empty.
func codeOfSource(source string) string {
	if source == "" {
		return ""
	}
	return source[1:]
}

// highlightSelected shows the row selected: its chosen side in the side-by-side layout, and
// otherwise the whole width.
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
