package watcher

import (
	"strings"

	tea "github.com/charmbracelet/bubbletea"

	"github.com/ghmeier/pr-tui/internal/plugin"
	"github.com/ghmeier/pr-tui/internal/ui"
)

type detail struct {
	header string
	body   string
}

func suggestionDetail(suggestions []suggestion) detail {
	headlines := make([]string, len(suggestions))
	var body strings.Builder
	for index, advice := range suggestions {
		headlines[index] = advice.headline()
		body.WriteString("## " + advice.headline() + "\n\n" + advice.reason + "\n\nMade at " + advice.madeAt.Format("15:04:05") + "\n\n")
	}
	return detail{
		header: suggestions[0].label + " · " + strings.Join(headlines, " · "),
		body:   body.String() + suggestions[0].url + "\n",
	}
}

type detailScreen struct {
	detail    detail
	selection plugin.Selection
	scrollBody
	renderedWidth int
}

func newDetailScreen(selection plugin.Selection, shown detail) *detailScreen {
	screen := &detailScreen{detail: shown, selection: selection, scrollBody: scrollBody{width: 120, height: 30}}
	screen.render()
	return screen
}

func (screen *detailScreen) render() {
	screen.lines = ui.RenderMarkdown(screen.detail.body, screen.width)
	screen.renderedWidth = screen.width
	screen.mouse.Selection.Clear()
}

func (screen *detailScreen) Init() tea.Cmd { return nil }

func (screen *detailScreen) Update(message tea.Msg) (plugin.Screen, tea.Cmd) {
	next, command := screen.update(message)
	screen.clamp()
	return next, command
}

func (screen *detailScreen) update(message tea.Msg) (plugin.Screen, tea.Cmd) {
	switch message := message.(type) {
	case tea.MouseMsg:
		return screen, screen.copySelected(message, screen.selection)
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

func (screen *detailScreen) View(width, height int) string {
	screen.width, screen.height = width, height
	if screen.renderedWidth != width {
		screen.render()
	}
	return strings.Join(append([]string{ui.BoldStyle.Render(screen.detail.header)}, screen.visible()...), "\n")
}

func (screen *detailScreen) Help() []string {
	return []string{"↑/↓", "scroll", "pgup/pgdn", "page"}
}
