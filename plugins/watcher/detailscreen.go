package watcher

import (
	"fmt"
	"strings"

	tea "github.com/charmbracelet/bubbletea"

	"github.com/ghmeier/pr-tui/internal/plugin"
	"github.com/ghmeier/pr-tui/internal/ui"
)

// detail is what the screen shows: a header line and a markdown body.
type detail struct {
	header string
	body   string
}

func turnDetail(finished turn) detail {
	outcome := "## Reply\n\n" + finished.reply
	if finished.failure != "" {
		outcome = "## Failed\n\n" + fenced(finished.failure)
	}
	return detail{
		header: fmt.Sprintf("Turn at %s, woken by %s", finished.started.Local().Format("15:04:05"), finished.wokenBy),
		body:   "## Prompt\n\n" + fenced(finished.prompt) + "\n\n" + outcome + "\n",
	}
}

func suggestionDetail(advice suggestion) detail {
	return detail{
		header: advice.label + " · " + advice.summaryHead(),
		body:   "## Reason\n\n" + advice.reason + "\n\n" + advice.url + "\n",
	}
}

func (advice suggestion) summaryHead() string { return "Suggests: " + advice.actionText() }

// fenced puts text in a code block that the text cannot end early, so the prompt keeps its lines.
func fenced(text string) string {
	longest, run := 0, 0
	for _, character := range text {
		if character == '`' {
			run++
			longest = max(longest, run)
		} else {
			run = 0
		}
	}
	fence := strings.Repeat("`", max(longest+1, 3))
	return fence + "\n" + text + "\n" + fence
}

// detailScreen shows a turn's prompt and reply, or a suggestion's reason, as rendered markdown.
type detailScreen struct {
	detail    detail
	selection plugin.Selection
	width     int
	height    int
	lines     []string
	// renderedWidth is the width the lines were wrapped for.
	renderedWidth int
	viewport      ui.Viewport
	mouse         ui.LineMouse
}

func newDetailScreen(selection plugin.Selection, shown detail) *detailScreen {
	screen := &detailScreen{detail: shown, selection: selection, width: 120, height: 30}
	screen.render()
	return screen
}

func (screen *detailScreen) render() {
	screen.lines = ui.RenderMarkdown(screen.detail.body, screen.width)
	screen.renderedWidth = screen.width
	screen.mouse.Selection.Clear()
}

func (screen *detailScreen) Init() tea.Cmd { return nil }

func (screen *detailScreen) rows() int {
	return max(screen.height-1, 1)
}

// Update ignores messages that are not keys or the mouse, because screens are given every message
// that the host does not handle.
func (screen *detailScreen) Update(message tea.Msg) (plugin.Screen, tea.Cmd) {
	next, command := screen.update(message)
	screen.viewport.Clamp(len(screen.lines), screen.rows())
	return next, command
}

func (screen *detailScreen) update(message tea.Msg) (plugin.Screen, tea.Cmd) {
	switch message := message.(type) {
	case tea.MouseMsg:
		if text, copied := screen.mouse.HandleScrolled(message, &screen.viewport, screen.rows(), screen.lines); copied {
			return screen, screen.selection.Run(plugin.Effect{Copy: text})
		}
	case tea.KeyMsg:
		return screen.handleKey(message.String())
	}
	return screen, nil
}

func (screen *detailScreen) handleKey(key string) (plugin.Screen, tea.Cmd) {
	screen.mouse.Selection.Clear()
	switch key {
	case "k":
		key = "up"
	case "j":
		key = "down"
	}
	if screen.viewport.Scroll(key, len(screen.lines), screen.rows()) {
		return screen, nil
	}
	if key == "esc" || key == "q" {
		return nil, nil
	}
	return screen, nil
}

// View adopts the size it is drawn at, and wraps the markdown again when the width changed.
func (screen *detailScreen) View(width, height int) string {
	screen.width, screen.height = width, height
	if screen.renderedWidth != width {
		screen.render()
	}
	body := screen.viewport.Visible(screen.lines, screen.rows())
	body = screen.mouse.Selection.Highlighted(body, screen.viewport.Offset, width)
	return strings.Join(append([]string{ui.BoldStyle.Render(screen.detail.header)}, body...), "\n")
}

func (screen *detailScreen) Status() string {
	return screen.viewport.Position(len(screen.lines), screen.rows())
}

func (screen *detailScreen) Help() []string {
	return []string{"↑/↓", "scroll", "pgup/pgdn", "page"}
}
