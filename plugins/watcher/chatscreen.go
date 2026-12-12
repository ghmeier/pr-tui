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

// chatRefresh is how often the chat draws again while the loop has work, so that a turn starting
// or ending shows up. With no work nothing changes without a message, so the chat does not tick.
const chatRefresh = time.Second

// chatTick is the message that the chat's own timer delivers.
type chatTick struct{}

// chatWake tells the chat that the loop may have work, so that it starts ticking if it is not.
type chatWake struct{}

// wakeChat is the command that delivers chatWake to the screens. Whatever hands the loop work
// returns it, because the chat stops ticking when the loop has none.
func wakeChat() tea.Msg { return chatWake{} }

// nothingToDo is what the agent replies when a wake needs no action.
const nothingToDo = "nothing to do"

// chatScreen is the conversation with the watcher: what the person said, what the watcher
// replied, and the actions it took. It reads the loop each time it draws.
type chatScreen struct {
	selection plugin.Selection
	loop      *turnLoop
	readOnly  func(name string) bool
	input     textinput.Model
	scrollBody
	// following keeps the newest line in view until the person scrolls up.
	following bool
	// ticking is whether a tick is on its way, so that a second timer never starts.
	ticking bool
	// replies are the rendered replies of finished turns by sequence, because rendering markdown
	// is slow and a finished turn never changes. They are for builtWidth.
	replies map[int][]string
	// builtVersion and builtWidth are the loop's version and the width the lines were drawn at, so that
	// nothing is wrapped again until one changes. A version of -1 means they were not drawn yet.
	builtVersion int
	builtWidth   int
}

func newChatScreen(selection plugin.Selection, loop *turnLoop, readOnly func(name string) bool) *chatScreen {
	input := textinput.New()
	input.Prompt = "> "
	input.Placeholder = "Message the watcher"
	// A static cursor needs no timer, so the input starts no background commands.
	input.Cursor.SetMode(cursor.CursorStatic)
	screen := &chatScreen{
		selection: selection, loop: loop, readOnly: readOnly, input: input,
		scrollBody: scrollBody{width: 120, height: 30}, following: true, replies: map[int][]string{}, builtVersion: -1, builtWidth: 120,
	}
	screen.refresh()
	return screen
}

func (screen *chatScreen) Init() tea.Cmd { return screen.startTicking() }

// startTicking starts the timer when the loop has work and none is running.
func (screen *chatScreen) startTicking() tea.Cmd {
	if screen.ticking || !screen.loop.hasWork() {
		return nil
	}
	screen.ticking = true
	return tea.Tick(chatRefresh, func(time.Time) tea.Msg { return chatTick{} })
}

// Update ignores messages that are not its own, because screens are given every message that the
// host does not handle.
func (screen *chatScreen) Update(message tea.Msg) (plugin.Screen, tea.Cmd) {
	next, command := screen.update(message)
	if next == nil {
		return nil, command
	}
	screen.clamp()
	screen.following = screen.viewport.Offset >= len(screen.lines)-screen.rows()
	return next, command
}

func (screen *chatScreen) update(message tea.Msg) (plugin.Screen, tea.Cmd) {
	switch message := message.(type) {
	case chatTick:
		screen.ticking = false
		return screen, screen.startTicking()
	case chatWake:
		return screen, screen.startTicking()
	case tea.MouseMsg:
		return screen, screen.copySelected(message, screen.selection)
	case tea.KeyMsg:
		return screen.handleKey(message)
	}
	return screen, nil
}

func (screen *chatScreen) handleKey(message tea.KeyMsg) (plugin.Screen, tea.Cmd) {
	screen.mouse.Selection.Clear()
	key := message.String()
	switch key {
	case "up", "down", "pgup", "pgdown":
		screen.viewport.Scroll(key, len(screen.lines), screen.rows())
		return screen, nil
	}
	if !screen.Typing() {
		// The host handles the other keys, such as q and the arrows, until enter asks for the input.
		if key == "enter" {
			screen.input.Focus()
		}
		return screen, nil
	}
	switch key {
	case "esc":
		screen.input.Blur()
		return screen, nil
	case "enter":
		if text := strings.TrimSpace(screen.input.Value()); text != "" {
			screen.loop.sendMessage(text)
			screen.input.SetValue("")
			screen.following = true
		}
		return screen, screen.startTicking()
	}
	var command tea.Cmd
	screen.input, command = screen.input.Update(message)
	return screen, command
}

// refresh redraws the lines from the loop's state when it or the width changed since they were last
// drawn, and stays at the bottom while following. Replies of turns that the loop no longer keeps
// are forgotten, so the cache does not outgrow the conversation.
func (screen *chatScreen) refresh() {
	if screen.builtVersion != screen.loop.currentVersion() || screen.builtWidth != screen.width {
		screen.rebuild()
	}
	// The height changes how many lines fit, so the bottom is found again even when nothing was drawn.
	if screen.following {
		screen.viewport.Offset = max(len(screen.lines)-screen.rows(), 0)
	}
}

// rebuild wraps the conversation again and clears what depended on the old width.
func (screen *chatScreen) rebuild() {
	if screen.builtWidth != screen.width {
		screen.replies = map[int][]string{}
		screen.mouse.Selection.Clear()
	}
	state := screen.loop.conversation()
	screen.lines = screen.conversationLines(state)
	screen.dropRepliesOfForgottenTurns(state.turns)
	screen.builtVersion, screen.builtWidth = state.version, screen.width
}

// View adopts the size it is drawn at, which wraps everything again when the width changed.
func (screen *chatScreen) View(width, height int) string {
	screen.width, screen.height = width, height
	screen.input.Width = max(width-ansi.StringWidth(screen.input.Prompt)-1, 1)
	screen.refresh()
	body := screen.visible()
	for len(body) < screen.rows() {
		body = append(body[:len(body):len(body)], "")
	}
	return strings.Join(append(body, screen.input.View()), "\n")
}

func (screen *chatScreen) dropRepliesOfForgottenTurns(kept []turn) {
	keptSequences := make(map[int]bool, len(kept))
	for _, finished := range kept {
		keptSequences[finished.sequence] = true
	}
	for sequence := range screen.replies {
		if !keptSequences[sequence] {
			delete(screen.replies, sequence)
		}
	}
}

// Typing is whether the input has the keyboard, so the host leaves it the keys that would move the
// focus or quit.
func (screen *chatScreen) Typing() bool { return screen.input.Focused() }

func (screen *chatScreen) Help() []string {
	if screen.Typing() {
		return []string{"enter", "send", "esc", "stop typing", "↑/↓", "scroll"}
	}
	return []string{"enter", "message", "↑/↓", "scroll"}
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
		entries = append(entries, []string{ui.DimStyle.Render("Paused: messages wait until you resume with p in the suggestions list.")})
	}
	if len(entries) == 0 {
		return []string{ui.DimStyle.Render("No conversation yet. Press enter to type a message.")}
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

// entryIndent sets an entry's text in from its header, as rendered markdown is.
const entryIndent = "  "

// wrapped breaks text into indented lines that fit the width, without the escape codes that could
// move the terminal.
func (screen *chatScreen) wrapped(text string) []string {
	width := max(screen.width-len(entryIndent), 1)
	lines := strings.Split(ansi.Wrap(strings.ReplaceAll(text, "\x1b", ""), width, ""), "\n")
	for index, line := range lines {
		lines[index] = entryIndent + line
	}
	return lines
}

func (screen *chatScreen) messageEntry(message, when string) []string {
	return append([]string{chatHeader("You", when)}, screen.wrapped(message)...)
}

func (screen *chatScreen) watcherEntry(finished turn, when string) []string {
	entry := []string{chatHeader("Watcher", when)}
	if finished.failure != "" {
		for _, line := range screen.wrapped("Failed: " + finished.failure) {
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
	line := entryIndent + strings.ReplaceAll(use.Name, "\x1b", "")
	if use.Input != "" {
		room := screen.width - ansi.StringWidth(line) - 1 - ansi.StringWidth(failedMark)
		line += " " + ansi.Truncate(strings.ReplaceAll(use.Input, "\x1b", ""), max(room, 1), "…")
	}
	line = ui.DimStyle.Render(line)
	if use.Failed {
		line += ui.RedStyle.Render(failedMark)
	}
	return line
}
