package agentplans

import (
	"os"
	"strings"

	tea "github.com/charmbracelet/bubbletea"

	"github.com/ghmeier/pr-tui/internal/plugin"
	"github.com/ghmeier/pr-tui/internal/ui"
)

type documentLoadedMessage struct {
	key  string
	body string
	err  error
}

// documentScreen shows a document's text as rendered markdown.
type documentScreen struct {
	settings settings
	row      Row
	// selection is what the screen was opened from, and how it hands effects to the board.
	selection plugin.Selection
	width     int
	height    int
	body      string
	lines     []string
	// renderedWidth is the width the lines were wrapped for.
	renderedWidth int
	loading       bool
	viewport      ui.Viewport
}

func newDocumentScreen(settings settings, selection plugin.Selection) *documentScreen {
	return &documentScreen{
		settings: settings, row: selection.Row.(Row), selection: selection, width: 120, height: 30, loading: true,
	}
}

func (screen *documentScreen) Init() tea.Cmd {
	row := screen.row
	return func() tea.Msg {
		body, err := os.ReadFile(row.Path)
		return documentLoadedMessage{key: row.Key(), body: string(body), err: err}
	}
}

func (screen *documentScreen) rows() int {
	return max(screen.height-1, 1)
}

func (screen *documentScreen) keepVisible() {
	screen.viewport.Clamp(len(screen.lines), screen.rows())
}

func (screen *documentScreen) show(body string) {
	screen.body = body
	screen.lines = ui.RenderMarkdown(body, screen.width)
	if len(screen.lines) == 0 {
		screen.lines = []string{ui.DimStyle.Render("This document is empty.")}
	}
	screen.renderedWidth = screen.width
}

// Update ignores messages about other documents, because screens are given every message that
// the host does not handle.
func (screen *documentScreen) Update(message tea.Msg) (plugin.Screen, tea.Cmd) {
	next, command := screen.update(message)
	screen.keepVisible()
	return next, command
}

func (screen *documentScreen) update(message tea.Msg) (plugin.Screen, tea.Cmd) {
	switch message := message.(type) {
	case documentLoadedMessage:
		if message.key != screen.row.Key() {
			return screen, nil
		}
		screen.loading = false
		if message.err != nil {
			screen.lines = []string{ui.DimStyle.Render("This document failed to load.")}
			return screen, screen.selection.Run(plugin.Effect{Notice: "Failed: " + ui.FirstLine(message.err)})
		}
		screen.show(withoutFrontMatter(message.body))
	case tea.MouseMsg:
		screen.viewport.Offset += ui.WheelScroll(message)
	case tea.KeyMsg:
		return screen.handleKey(message.String())
	}
	return screen, nil
}

func (screen *documentScreen) handleKey(key string) (plugin.Screen, tea.Cmd) {
	switch key {
	case "k":
		key = "up"
	case "j":
		key = "down"
	}
	if screen.viewport.Scroll(key, screen.rows()) {
		return screen, nil
	}
	switch key {
	case "esc", "q":
		return nil, nil
	case "v":
		return screen, screen.selection.Run(screen.settings.openInEditor(screen.row))
	case statusKey:
		return screen, screen.selection.RunAction(statusKey)
	}
	return screen, nil
}

// View adopts the size it is drawn at, and wraps the markdown again when the width changed.
func (screen *documentScreen) View(width, height int) string {
	screen.width, screen.height = width, height
	if !screen.loading && screen.body != "" && screen.renderedWidth != width {
		screen.show(screen.body)
	}
	screen.keepVisible()
	header := ui.BoldStyle.Render(screen.row.Repository+" "+screen.row.Doc.File) + "  " + screen.row.Doc.Title
	body := []string{ui.DimStyle.Render("Loading…")}
	if !screen.loading {
		body = screen.viewport.Visible(screen.lines, screen.rows())
	}
	return strings.Join(append([]string{header}, body...), "\n")
}

func (screen *documentScreen) Status() string {
	return screen.viewport.Position(len(screen.lines), screen.rows())
}

func (screen *documentScreen) Help() []string {
	return []string{"↑/↓", "scroll", "pgup/pgdn", "page", "v", screen.settings.editor.Name, statusKey, "status"}
}
