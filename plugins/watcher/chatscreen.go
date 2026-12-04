package watcher

import (
	"strings"
	"time"

	"github.com/charmbracelet/bubbles/cursor"
	"github.com/charmbracelet/bubbles/textinput"
	tea "github.com/charmbracelet/bubbletea"
	"github.com/charmbracelet/x/ansi"

	"github.com/ghmeier/pr-tui/internal/plugin"
	"github.com/ghmeier/pr-tui/internal/ui"
)

// chatRefresh is how often the chat draws again with nothing else happening, so that a turn
// starting or ending shows up.
const chatRefresh = time.Second

// chatTick is the message that the chat's own timer delivers.
type chatTick struct{}

// nothingToDo is what the agent replies when a wake needs no action.
const nothingToDo = "nothing to do"

// chatScreen is the conversation with the watcher: what the person said, what the watcher
// replied, and the actions it took. It reads the loop each time it draws.
type chatScreen struct {
	selection plugin.Selection
	loop      *turnLoop
	readOnly  func(name string) bool
	input     textinput.Model
	width     int
	height    int
	lines     []string
	viewport  ui.Viewport
	mouse     ui.LineMouse
	// following keeps the newest line in view until the person scrolls up.
	following bool
	// replies are the rendered replies of finished turns by sequence, because rendering markdown
	// is slow and a finished turn never changes. They are for renderedWidth.
	replies       map[int][]string
	renderedWidth int
}

func newChatScreen(selection plugin.Selection, loop *turnLoop, readOnly func(name string) bool) *chatScreen {
	input := textinput.New()
	input.Prompt = "> "
	input.Placeholder = "Message the watcher"
	// A static cursor needs no timer, so the input starts no background commands.
	input.Cursor.SetMode(cursor.CursorStatic)
	input.Focus()
	screen := &chatScreen{
		selection: selection, loop: loop, readOnly: readOnly, input: input,
		width: 120, height: 30, following: true, replies: map[int][]string{}, renderedWidth: 120,
	}
	screen.refresh()
	return screen
}

func (screen *chatScreen) Init() tea.Cmd { return screen.tick() }

func (screen *chatScreen) tick() tea.Cmd {
	return tea.Tick(chatRefresh, func(time.Time) tea.Msg { return chatTick{} })
}

// rows is the height of the body, which leaves the last line for the input.
func (screen *chatScreen) rows() int {
	return max(screen.height-1, 1)
}

// Update ignores messages that are not its own, because screens are given every message that the
// host does not handle.
func (screen *chatScreen) Update(message tea.Msg) (plugin.Screen, tea.Cmd) {
	screen.refresh()
	next, command := screen.update(message)
	if next == nil {
		return nil, command
	}
	screen.viewport.Clamp(len(screen.lines), screen.rows())
	screen.following = screen.viewport.Offset >= len(screen.lines)-screen.rows()
	return next, command
}

func (screen *chatScreen) update(message tea.Msg) (plugin.Screen, tea.Cmd) {
	switch message := message.(type) {
	case chatTick:
		return screen, screen.tick()
	case tea.MouseMsg:
		if text, copied := screen.mouse.HandleScrolled(message, &screen.viewport, screen.rows(), screen.lines); copied {
			return screen, screen.selection.Run(plugin.Effect{Copy: text})
		}
	case tea.KeyMsg:
		return screen.handleKey(message)
	}
	return screen, nil
}

func (screen *chatScreen) handleKey(message tea.KeyMsg) (plugin.Screen, tea.Cmd) {
	screen.mouse.Selection.Clear()
	key := message.String()
	switch key {
	case "esc":
		return nil, nil
	case "enter":
		if text := strings.TrimSpace(screen.input.Value()); text != "" {
			screen.loop.sendMessage(text)
			screen.input.SetValue("")
			screen.following = true
		}
		return screen, nil
	case "up", "down", "pgup", "pgdown":
		screen.viewport.Scroll(key, len(screen.lines), screen.rows())
		return screen, nil
	}
	var command tea.Cmd
	screen.input, command = screen.input.Update(message)
	return screen, command
}

// refresh redraws the lines from the loop's state, and stays at the bottom while following.
func (screen *chatScreen) refresh() {
	screen.lines = screen.conversationLines(screen.loop.conversation())
	if screen.following {
		screen.viewport.Offset = max(len(screen.lines)-screen.rows(), 0)
	}
}

// View adopts the size it is drawn at, and wraps everything again when the width changed.
func (screen *chatScreen) View(width, height int) string {
	if screen.renderedWidth != width {
		screen.renderedWidth = width
		screen.replies = map[int][]string{}
		screen.mouse.Selection.Clear()
	}
	screen.width, screen.height = width, height
	screen.input.Width = max(width-ansi.StringWidth(screen.input.Prompt)-1, 1)
	screen.refresh()
	body := screen.viewport.Visible(screen.lines, screen.rows())
	body = screen.mouse.Selection.Highlighted(body, screen.viewport.Offset, width)
	for len(body) < screen.rows() {
		body = append(body[:len(body):len(body)], "")
	}
	return strings.Join(append(body, screen.input.View()), "\n")
}

func (screen *chatScreen) Status() string {
	return screen.viewport.Position(len(screen.lines), screen.rows())
}

func (screen *chatScreen) Help() []string {
	return []string{"enter", "send", "↑/↓", "scroll", "esc", "close"}
}

// conversationLines draws the turns oldest first, then the messages still waiting, then what the
// watcher is doing. Entries are separated by one blank line.
func (screen *chatScreen) conversationLines(state conversation) []string {
	var entries [][]string
	for index := len(state.turns) - 1; index >= 0; index-- {
		finished := state.turns[index]
		if !screen.worthShowing(finished) {
			continue
		}
		when := finished.started.Local().Format("15:04:05")
		for _, message := range finished.messages {
			entries = append(entries, screen.messageEntry(message, when))
		}
		entries = append(entries, screen.watcherEntry(finished, when))
	}
	for _, message := range state.queued {
		entries = append(entries, screen.messageEntry(message, "waiting"))
	}
	if state.working {
		entries = append(entries, []string{ui.DimStyle.Render("Watcher is working…")})
	}
	if state.paused {
		entries = append(entries, []string{ui.DimStyle.Render("Paused: messages wait until you resume with p on the Watcher board.")})
	}
	if len(entries) == 0 {
		return []string{ui.DimStyle.Render("No conversation yet. Type a message below.")}
	}
	var lines []string
	for index, entry := range entries {
		if index > 0 {
			lines = append(lines, "")
		}
		lines = append(lines, entry...)
	}
	return lines
}

// worthShowing is false for a turn that only found nothing to do after events, which would fill
// the chat with turns nobody asked for.
func (screen *chatScreen) worthShowing(finished turn) bool {
	if len(finished.messages) > 0 || finished.failure != "" || len(screen.actingToolUses(finished)) > 0 {
		return true
	}
	reply := strings.TrimSpace(strings.TrimRight(strings.TrimSpace(finished.reply), "."))
	return !strings.EqualFold(reply, nothingToDo)
}

func (screen *chatScreen) actingToolUses(finished turn) []ToolUse {
	var acting []ToolUse
	for _, use := range finished.toolUses {
		if !screen.readOnly(use.Name) {
			acting = append(acting, use)
		}
	}
	return acting
}

func chatHeader(speaker, when string) string {
	return ui.BoldStyle.Render(speaker + " · " + when)
}

func (screen *chatScreen) messageEntry(message, when string) []string {
	message = strings.ReplaceAll(message, "\x1b", "")
	return append([]string{chatHeader("You", when)}, strings.Split(ansi.Wrap(message, screen.width, ""), "\n")...)
}

func (screen *chatScreen) watcherEntry(finished turn, when string) []string {
	entry := []string{chatHeader("Watcher", when)}
	if finished.failure != "" {
		failure := strings.ReplaceAll("Failed: "+finished.failure, "\x1b", "")
		for _, line := range strings.Split(ansi.Wrap(failure, screen.width, ""), "\n") {
			entry = append(entry, ui.RedStyle.Render(line))
		}
		return entry
	}
	reply, rendered := screen.replies[finished.sequence]
	if !rendered {
		reply = ui.RenderMarkdown(finished.reply, screen.width)
		screen.replies[finished.sequence] = reply
	}
	entry = append(entry, reply...)
	for _, use := range screen.actingToolUses(finished) {
		entry = append(entry, screen.toolUseLine(use))
	}
	return entry
}

// toolUseLine is the tool's name and its input cut to fit, with a mark when the tool failed.
func (screen *chatScreen) toolUseLine(use ToolUse) string {
	failedMark := ""
	if use.Failed {
		failedMark = " — failed"
	}
	line := strings.ReplaceAll(use.Name, "\x1b", "")
	if use.Input != "" {
		room := screen.width - ansi.StringWidth(line) - 1 - ansi.StringWidth(failedMark)
		line += " " + ansi.Truncate(strings.ReplaceAll(use.Input, "\x1b", ""), max(room, 1), "…")
	}
	if use.Failed {
		line += ui.RedStyle.Render(failedMark)
	}
	return line
}
