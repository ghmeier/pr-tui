package agentplans

import (
	"os"
	"strings"

	tea "github.com/charmbracelet/bubbletea"
	"github.com/charmbracelet/lipgloss"
	"github.com/charmbracelet/x/ansi"

	"github.com/ghmeier/pr-tui/internal/plugin"
	"github.com/ghmeier/pr-tui/internal/ui"
)

// messageKey and watchKey are keys that other plugins add to the board, and that the document
// screen passes on to them.
const (
	messageKey = "c"
	watchKey   = "C"
)

const (
	// notesShownFrom is the narrowest screen that has room for the notes beside the document.
	notesShownFrom = 100
	// notesLimit is how many of a document's newest notes are read.
	notesLimit = 50
	notesRule  = "│ "
)

type documentLoadedMessage struct {
	key  string
	body string
	err  error
}

type notesLoadedMessage struct {
	key   string
	notes []note
	err   error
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
	mouse         ui.LineMouse
	// notes are the document's notes, newest first, once they have loaded. They scroll on their own.
	notes         []note
	notesError    error
	notesLoading  bool
	notesViewport ui.Viewport
	// drawnNotes are the notes panel's lines at drawnNotesWidth, kept because wrapping every note
	// is too slow to repeat on each frame and wheel event. It is empty until the panel is drawn,
	// and again whenever the notes change.
	drawnNotes      []string
	drawnNotesWidth int
}

func newDocumentScreen(settings settings, selection plugin.Selection) *documentScreen {
	return &documentScreen{
		settings: settings, row: selection.Row.(Row), selection: selection, width: 120, height: 30, loading: true, notesLoading: true,
	}
}

func (screen *documentScreen) Init() tea.Cmd {
	row := screen.row
	loadDocument := func() tea.Msg {
		body, err := os.ReadFile(row.Path)
		return documentLoadedMessage{key: row.Key(), body: string(body), err: err}
	}
	loadNotes := func() tea.Msg {
		notes, err := notesIn(row.Checkout, row.Doc.File, notesLimit)
		return notesLoadedMessage{key: row.Key(), notes: notes, err: err}
	}
	return tea.Batch(loadDocument, loadNotes)
}

// splitWidths are the widths of the document column and the notes panel, with the rule between
// them. The panel is zero on a screen too narrow to show it.
func (screen *documentScreen) splitWidths() (documentWidth, notesWidth int) {
	if screen.width < notesShownFrom {
		return screen.width, 0
	}
	documentWidth = screen.width * 2 / 3
	return documentWidth, screen.width - documentWidth - lipgloss.Width(notesRule)
}

func (screen *documentScreen) rows() int {
	return max(screen.height-1, 1)
}

func (screen *documentScreen) show(body string) {
	screen.body = body
	documentWidth, _ := screen.splitWidths()
	screen.lines = ui.RenderMarkdown(body, documentWidth)
	if len(screen.lines) == 0 {
		screen.lines = []string{ui.DimStyle.Render("This document is empty.")}
	}
	screen.renderedWidth = documentWidth
	screen.mouse.Selection.Clear()
}

// Update ignores messages about other documents, because screens are given every message that
// the host does not handle.
func (screen *documentScreen) Update(message tea.Msg) (plugin.Screen, tea.Cmd) {
	next, command := screen.update(message)
	screen.viewport.Clamp(len(screen.lines), screen.rows())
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
	case notesLoadedMessage:
		if message.key == screen.row.Key() {
			screen.notes, screen.notesError, screen.notesLoading = message.notes, message.err, false
			screen.drawnNotes = nil
		}
	case tea.MouseMsg:
		return screen, screen.handleMouse(message)
	case tea.KeyMsg:
		return screen.handleKey(message.String())
	}
	return screen, nil
}

// handleMouse scrolls with the wheel, and selects and copies lines with the left button. Over the
// notes panel the wheel scrolls the notes and nothing is selected, though a drag that began in
// the document keeps going and ends there.
func (screen *documentScreen) handleMouse(event tea.MouseMsg) tea.Cmd {
	if documentWidth, notesWidth := screen.splitWidths(); notesWidth > 0 && event.X >= documentWidth {
		if scrolled := ui.WheelScroll(event); scrolled != 0 {
			screen.notesViewport.Offset += scrolled
			screen.notesViewport.Clamp(len(screen.noteLines(notesWidth)), screen.rows())
			return nil
		}
		if event.Button == tea.MouseButtonLeft && event.Action == tea.MouseActionPress {
			return nil
		}
	}
	lines := screen.lines
	if screen.loading {
		lines = nil
	}
	if text, copied := screen.mouse.HandleScrolled(event, &screen.viewport, screen.rows(), lines); copied {
		return screen.selection.Run(plugin.Effect{Copy: text})
	}
	return nil
}

func (screen *documentScreen) handleKey(key string) (plugin.Screen, tea.Cmd) {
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
	switch key {
	case "esc", "q":
		return nil, nil
	case "v":
		return screen, screen.selection.Run(screen.settings.openInEditor(screen.row))
	case statusKey, messageKey, watchKey:
		return screen, screen.selection.RunAction(key)
	}
	return screen, nil
}

// View adopts the size it is drawn at, and wraps the markdown again when the width of its column
// changed.
func (screen *documentScreen) View(width, height int) string {
	screen.width, screen.height = width, height
	documentWidth, notesWidth := screen.splitWidths()
	if !screen.loading && screen.body != "" && screen.renderedWidth != documentWidth {
		screen.show(screen.body)
	}
	header := ui.BoldStyle.Render(screen.row.Repository+" "+screen.row.Doc.File) + "  " + screen.row.Doc.Title
	body := []string{ui.DimStyle.Render("Loading…")}
	if !screen.loading {
		body = screen.viewport.Visible(screen.lines, screen.rows())
		body = screen.mouse.Selection.Highlighted(body, screen.viewport.Offset, documentWidth)
	}
	if notesWidth == 0 {
		return strings.Join(append([]string{header}, body...), "\n")
	}
	notes := screen.notesViewport.Visible(screen.noteLines(notesWidth), screen.rows())
	rule := ui.DimStyle.Render(notesRule)
	lines := []string{header}
	for row := 0; row < screen.rows(); row++ {
		lines = append(lines, ui.Fit(lineAt(body, row), documentWidth)+rule+lineAt(notes, row))
	}
	return strings.Join(lines, "\n")
}

func lineAt(lines []string, row int) string {
	if row < len(lines) {
		return lines[row]
	}
	return ""
}

// wrapped breaks the text into lines no wider than the width.
func wrapped(text string, width int) []string {
	return strings.Split(ansi.Wrap(text, width, ""), "\n")
}

// noteLines is the notes panel at the width, drawn again only when the width or the notes change.
func (screen *documentScreen) noteLines(width int) []string {
	if screen.drawnNotes == nil || screen.drawnNotesWidth != width {
		screen.drawnNotes, screen.drawnNotesWidth = screen.drawNoteLines(width), width
	}
	return screen.drawnNotes
}

// drawNoteLines draws the notes panel at the width: its title, then each note's date and author
// over its text, or what stands in for the notes while there are none to show.
func (screen *documentScreen) drawNoteLines(width int) []string {
	lines := []string{ui.BoldStyle.Render("Notes")}
	switch {
	case screen.notesLoading:
		return append(lines, ui.DimStyle.Render("Loading…"))
	case screen.notesError != nil:
		for _, line := range wrapped("Notes failed to load: "+ui.FirstLine(screen.notesError), width) {
			lines = append(lines, ui.DimStyle.Render(line))
		}
		return lines
	case len(screen.notes) == 0:
		return append(lines, ui.DimStyle.Render("No notes yet."))
	}
	for _, note := range screen.notes {
		heading := note.Written.Local().Format("2006-01-02 15:04") + "  " + note.Author
		lines = append(lines, ui.DimStyle.Render(ansi.Truncate(heading, width, "…")))
		lines = append(lines, wrapped(note.Text, width)...)
		lines = append(lines, "")
	}
	return lines
}

func (screen *documentScreen) Status() string {
	return screen.viewport.Position(len(screen.lines), screen.rows())
}

// Help lists the keys that other plugins add to the board only while they apply to the document.
func (screen *documentScreen) Help() []string {
	help := []string{"↑/↓", "scroll", "pgup/pgdn", "page", "v", screen.settings.editor.Name, statusKey, "status"}
	for _, key := range []string{messageKey, watchKey} {
		if label, applies := screen.selection.ActionLabel(key); applies {
			help = append(help, key, label)
		}
	}
	return help
}
