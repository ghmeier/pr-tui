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

const chatRefresh = time.Second

type chatTick struct{}

type chatWake struct{}

func wakeChat() tea.Msg { return chatWake{} }

const nothingToDo = "nothing to do"

type chatScreen struct {
	selection plugin.Selection
	loop      *turnLoop
	readOnly  func(name string) bool
	input     textinput.Model
	scrollBody
	following    bool
	ticking      bool
	replies      map[int][]string
	builtVersion int
	builtWidth   int
}

func newChatScreen(selection plugin.Selection, loop *turnLoop, readOnly func(name string) bool) *chatScreen {
	input := textinput.New()
	input.Prompt = "> "
	input.Placeholder = "Message the watcher"
	input.Cursor.SetMode(cursor.CursorStatic)
	screen := &chatScreen{
		selection: selection, loop: loop, readOnly: readOnly, input: input,
		scrollBody: scrollBody{width: 120, height: 30}, following: true, replies: map[int][]string{}, builtVersion: -1, builtWidth: 120,
	}
	screen.refresh()
	return screen
}

func (screen *chatScreen) Init() tea.Cmd { return screen.startTicking() }

func (screen *chatScreen) startTicking() tea.Cmd {
	if screen.ticking || !screen.loop.hasWork() {
		return nil
	}
	screen.ticking = true
	return tea.Tick(chatRefresh, func(time.Time) tea.Msg { return chatTick{} })
}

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

func (screen *chatScreen) refresh() {
	if screen.builtVersion != screen.loop.currentVersion() || screen.builtWidth != screen.width {
		screen.rebuild()
	}
	if screen.following {
		screen.viewport.Offset = max(len(screen.lines)-screen.rows(), 0)
	}
}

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

func (screen *chatScreen) Typing() bool { return screen.input.Focused() }

func (screen *chatScreen) Help() []string {
	if screen.Typing() {
		return []string{"enter", "send", "esc", "stop typing", "↑/↓", "scroll"}
	}
	return []string{"enter", "message", "↑/↓", "scroll"}
}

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
