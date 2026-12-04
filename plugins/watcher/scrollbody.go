package watcher

import (
	tea "github.com/charmbracelet/bubbletea"

	"github.com/ghmeier/pr-tui/internal/plugin"
	"github.com/ghmeier/pr-tui/internal/ui"
)

// scrollBody is the scrolling, selectable text that fills a screen below one fixed line, which is
// the header of the detail screen and the input of the chat.
type scrollBody struct {
	width    int
	height   int
	lines    []string
	viewport ui.Viewport
	mouse    ui.LineMouse
}

// rows is the height of the body, which leaves the one fixed line.
func (body *scrollBody) rows() int {
	return max(body.height-1, 1)
}

// clamp keeps the viewport inside the lines after they or the height changed.
func (body *scrollBody) clamp() {
	body.viewport.Clamp(len(body.lines), body.rows())
}

// visible is the lines in view, with the selection highlighted.
func (body *scrollBody) visible() []string {
	shown := body.viewport.Visible(body.lines, body.rows())
	return body.mouse.Selection.Highlighted(shown, body.viewport.Offset, body.width)
}

// copySelected scrolls or selects with the mouse, and returns the command that copies the text
// once a selection is finished, or nil.
func (body *scrollBody) copySelected(message tea.MouseMsg, selection plugin.Selection) tea.Cmd {
	if text, copied := body.mouse.HandleScrolled(message, &body.viewport, body.rows(), body.lines); copied {
		return selection.Run(plugin.Effect{Copy: text})
	}
	return nil
}

func (body *scrollBody) Status() string {
	return body.viewport.Position(len(body.lines), body.rows())
}
