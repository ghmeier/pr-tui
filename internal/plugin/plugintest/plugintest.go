// Package plugintest drives a host's model in tests, the way the Bubble Tea runtime would:
// every command is run and its message delivered, and every update is drawn. The host's models
// update in place, so the helpers do not return the model.
package plugintest

import (
	"sync"
	"testing"
	"time"

	tea "github.com/charmbracelet/bubbletea"

	"github.com/ghmeier/pr-tui/internal/shell"
	"github.com/ghmeier/pr-tui/internal/ui"
)

func KeyMessage(key string) tea.KeyMsg {
	switch key {
	case "enter":
		return tea.KeyMsg{Type: tea.KeyEnter}
	case "esc":
		return tea.KeyMsg{Type: tea.KeyEsc}
	case "down":
		return tea.KeyMsg{Type: tea.KeyDown}
	case "up":
		return tea.KeyMsg{Type: tea.KeyUp}
	case "tab":
		return tea.KeyMsg{Type: tea.KeyTab}
	case "shift+tab":
		return tea.KeyMsg{Type: tea.KeyShiftTab}
	case "ctrl+s":
		return tea.KeyMsg{Type: tea.KeyCtrlS}
	case "ctrl+c":
		return tea.KeyMsg{Type: tea.KeyCtrlC}
	case "left":
		return tea.KeyMsg{Type: tea.KeyLeft}
	case "right":
		return tea.KeyMsg{Type: tea.KeyRight}
	case "pgup":
		return tea.KeyMsg{Type: tea.KeyPgUp}
	case "pgdown":
		return tea.KeyMsg{Type: tea.KeyPgDown}
	case "home":
		return tea.KeyMsg{Type: tea.KeyHome}
	case "end":
		return tea.KeyMsg{Type: tea.KeyEnd}
	case "backspace":
		return tea.KeyMsg{Type: tea.KeyBackspace}
	case "ctrl+p":
		return tea.KeyMsg{Type: tea.KeyCtrlP}
	case "ctrl+n":
		return tea.KeyMsg{Type: tea.KeyCtrlN}
	case " ":
		return tea.KeyMsg{Type: tea.KeySpace, Runes: []rune(" ")}
	}
	return tea.KeyMsg{Type: tea.KeyRunes, Runes: []rune(key)}
}

// run runs a command and returns the messages it produced. The commands of a batch run at the
// same time, as they do in the program, and their messages come back in the batch's order.
func run(command tea.Cmd) []tea.Msg {
	if command == nil {
		return nil
	}
	message := command()
	batch, isBatch := message.(tea.BatchMsg)
	if !isBatch {
		if message == nil {
			return nil
		}
		return []tea.Msg{message}
	}
	results := make([][]tea.Msg, len(batch))
	var group sync.WaitGroup
	for index, member := range batch {
		group.Add(1)
		go func() {
			defer group.Done()
			results[index] = run(member)
		}()
	}
	group.Wait()
	var messages []tea.Msg
	for _, result := range results {
		messages = append(messages, result...)
	}
	return messages
}

// Settle runs the command, delivers its messages to the model, and does the same for every
// command that follows, until nothing is left to run. A command that blocks, such as a
// timer, blocks the test, so the model's refresh timer is never started here.
func Settle(t *testing.T, model tea.Model, command tea.Cmd) {
	t.Helper()
	for _, message := range run(command) {
		_, next := model.Update(message)
		model.View()
		Settle(t, model, next)
	}
}

// Start loads every board and waits for the column data to arrive.
func Start(t *testing.T, model interface {
	tea.Model
	RefreshAll() tea.Cmd
}) {
	t.Helper()
	Settle(t, model, model.RefreshAll())
}

// Send delivers one message and settles what follows.
func Send(t *testing.T, model tea.Model, message tea.Msg) {
	t.Helper()
	_, command := model.Update(message)
	model.View()
	Settle(t, model, command)
}

// Mouse delivers one mouse event and settles what follows.
func Mouse(t *testing.T, model tea.Model, button tea.MouseButton, action tea.MouseAction) {
	t.Helper()
	Send(t, model, tea.MouseMsg{Button: button, Action: action})
}

// Click presses and releases the left button at the position.
func Click(t *testing.T, model tea.Model, x, y int) {
	t.Helper()
	Send(t, model, tea.MouseMsg{X: x, Y: y, Button: tea.MouseButtonLeft, Action: tea.MouseActionPress})
	Send(t, model, tea.MouseMsg{X: x, Y: y, Button: tea.MouseButtonLeft, Action: tea.MouseActionRelease})
}

// Drag presses the left button at the first position, moves to the second with it held, and
// releases it there.
func Drag(t *testing.T, model tea.Model, fromX, fromY, toX, toY int) {
	t.Helper()
	Send(t, model, tea.MouseMsg{X: fromX, Y: fromY, Button: tea.MouseButtonLeft, Action: tea.MouseActionPress})
	Send(t, model, tea.MouseMsg{X: toX, Y: toY, Button: tea.MouseButtonLeft, Action: tea.MouseActionMotion})
	Send(t, model, tea.MouseMsg{X: toX, Y: toY, Button: tea.MouseButtonLeft, Action: tea.MouseActionRelease})
}

// ReplaceClipboard records what the host copies, and has the copy fail with the error, until the
// test ends.
func ReplaceClipboard(t *testing.T, err error) *[]string {
	t.Helper()
	var copied []string
	original := shell.WriteClipboard
	shell.WriteClipboard = func(text string) error {
		copied = append(copied, text)
		return err
	}
	t.Cleanup(func() { shell.WriteClipboard = original })
	return &copied
}

// FreezeClock stops the clock that recognises double clicks, so that clicks made one after the
// other in a test are within the double click interval, until the test ends. The returned time
// can be moved forward.
func FreezeClock(t *testing.T) *time.Time {
	t.Helper()
	frozen := time.Date(2026, 1, 2, 3, 4, 5, 0, time.UTC)
	original := ui.Now
	ui.Now = func() time.Time { return frozen }
	t.Cleanup(func() { ui.Now = original })
	return &frozen
}

// Press presses the keys in order, settling the commands after each.
func Press(t *testing.T, model tea.Model, keys ...string) {
	t.Helper()
	for _, key := range keys {
		Send(t, model, KeyMessage(key))
	}
}

func Resize(t *testing.T, model tea.Model, width, height int) {
	t.Helper()
	Send(t, model, tea.WindowSizeMsg{Width: width, Height: height})
}

// Quits reports whether pressing the key asks the program to quit.
func Quits(model tea.Model, key string) bool {
	_, command := model.Update(KeyMessage(key))
	if command == nil {
		return false
	}
	_, quit := command().(tea.QuitMsg)
	return quit
}
