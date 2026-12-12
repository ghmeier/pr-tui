package watcher

import (
	tea "github.com/charmbracelet/bubbletea"

	"github.com/ghmeier/pr-tui/internal/plugin"
	"github.com/ghmeier/pr-tui/internal/ui"
)

type scrollBody struct {
	width    int
	height   int
	lines    []string
	viewport ui.Viewport
	mouse    ui.LineMouse
}

func (body *scrollBody) rows() int {
	return max(body.height-1, 1)
}

func (body *scrollBody) clamp() {
	body.viewport.Clamp(len(body.lines), body.rows())
}

func (body *scrollBody) visible() []string {
	shown := body.viewport.Visible(body.lines, body.rows())
	return body.mouse.Selection.Highlighted(shown, body.viewport.Offset, body.width)
}

func (body *scrollBody) copySelected(message tea.MouseMsg, selection plugin.Selection) tea.Cmd {
	if text, copied := body.mouse.HandleScrolled(message, &body.viewport, body.rows(), body.lines); copied {
		return selection.Run(plugin.Effect{Copy: text})
	}
	return nil
}

func (body *scrollBody) Status() string {
	return body.viewport.Position(len(body.lines), body.rows())
}
