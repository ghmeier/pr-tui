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

func Settle(t *testing.T, model tea.Model, command tea.Cmd) {
	t.Helper()
	for _, message := range run(command) {
		_, next := model.Update(message)
		model.View()
		Settle(t, model, next)
	}
}

func Start(t *testing.T, model interface {
	tea.Model
	RefreshAll() tea.Cmd
}) {
	t.Helper()
	Settle(t, model, model.RefreshAll())
}

func Send(t *testing.T, model tea.Model, message tea.Msg) {
	t.Helper()
	_, command := model.Update(message)
	model.View()
	Settle(t, model, command)
}

func Mouse(t *testing.T, model tea.Model, button tea.MouseButton, action tea.MouseAction) {
	t.Helper()
	Send(t, model, tea.MouseMsg{Button: button, Action: action})
}

func Click(t *testing.T, model tea.Model, x, y int) {
	t.Helper()
	Send(t, model, tea.MouseMsg{X: x, Y: y, Button: tea.MouseButtonLeft, Action: tea.MouseActionPress})
	Send(t, model, tea.MouseMsg{X: x, Y: y, Button: tea.MouseButtonLeft, Action: tea.MouseActionRelease})
}

func Drag(t *testing.T, model tea.Model, fromX, fromY, toX, toY int) {
	t.Helper()
	Send(t, model, tea.MouseMsg{X: fromX, Y: fromY, Button: tea.MouseButtonLeft, Action: tea.MouseActionPress})
	Send(t, model, tea.MouseMsg{X: toX, Y: toY, Button: tea.MouseButtonLeft, Action: tea.MouseActionMotion})
	Send(t, model, tea.MouseMsg{X: toX, Y: toY, Button: tea.MouseButtonLeft, Action: tea.MouseActionRelease})
}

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

func FreezeClock(t *testing.T) *time.Time {
	t.Helper()
	frozen := time.Date(2026, 1, 2, 3, 4, 5, 0, time.UTC)
	original := ui.Now
	ui.Now = func() time.Time { return frozen }
	t.Cleanup(func() { ui.Now = original })
	return &frozen
}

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

func Quits(model tea.Model, key string) bool {
	_, command := model.Update(KeyMessage(key))
	if command == nil {
		return false
	}
	_, quit := command().(tea.QuitMsg)
	return quit
}
