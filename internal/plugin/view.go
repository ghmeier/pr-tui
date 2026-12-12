package plugin

import (
	"fmt"
	"slices"
	"strconv"
	"strings"
	"time"

	"github.com/charmbracelet/lipgloss"
	"github.com/charmbracelet/x/ansi"

	"github.com/ghmeier/pr-tui/internal/ui"
)

// tableRows is how many rows of its table the focused board shows.
func (m *Model) tableRows() int {
	return m.paneOf(m.active).tableRows()
}

// urgentStatus is what the status line says before anything about where the person is: a choice,
// a question, or the board's notice. It reports false when there is none of them.
func (m *Model) urgentStatus(board *boardState) (string, bool) {
	switch {
	case m.menuOpen():
		return "", true
	case m.mode == choiceMode:
		return m.choice.line(), true
	case m.mode == confirmMode:
		return ui.KeyStyle.Render(m.question) + "  " + ui.HelpLine("y", "yes", "n", "no"), true
	case board.notice != "" && board.running > 1:
		return fmt.Sprintf("%s (%d running)", board.notice, board.running), true
	case board.notice != "":
		return board.notice, true
	}
	return "", false
}

func (m *Model) statusLine(board *boardState) string {
	if line, found := m.urgentStatus(board); found {
		return line
	}
	status := ui.DimStyle.Render("Loading…")
	if !board.loadedAt.IsZero() || !board.restoredAt.IsZero() {
		freshness := m.freshnessOf(board)
		status = ui.DimStyle.Render(fmt.Sprintf(
			"%d of %d %s · %s · refreshes every %s",
			len(board.visible), len(board.rows), board.spec.RowNoun, freshness, intervalText(m.delayOf(board)),
		))
	}
	if m.toolNotice != "" {
		return m.toolNotice + ui.DimStyle.Render(" · ") + status
	}
	return status
}

// freshnessOf says how current the rows of a board that has some are.
func (m *Model) freshnessOf(board *boardState) string {
	if board.loadedAt.IsZero() {
		saved := "saved " + m.savedTimeText(board.restoredAt)
		if board.loading {
			return saved + " · refreshing…"
		}
		return saved
	}
	if board.loading {
		return "refreshing…"
	}
	return "updated " + board.loadedAt.Format("15:04")
}

// savedTimeText is the time of day that rows were saved, with the date when it was not today.
func (m *Model) savedTimeText(saved time.Time) string {
	now := m.now()
	saved = saved.In(now.Location())
	if saved.YearDay() == now.YearDay() && saved.Year() == now.Year() {
		return saved.Format("15:04")
	}
	return saved.Format("Jan 2 15:04")
}

// intervalText says a refresh interval in whole minutes where it can, as in "3 minutes". A
// single minute or second has no number, so the status line reads "every second".
func intervalText(interval time.Duration) string {
	switch {
	case interval == time.Minute:
		return "minute"
	case interval == time.Second:
		return "second"
	case interval%time.Minute == 0:
		return fmt.Sprintf("%d minutes", interval/time.Minute)
	}
	return fmt.Sprintf("%d seconds", int(interval.Round(time.Second)/time.Second))
}

func (m *Model) help() string {
	switch m.mode {
	case filterMode:
		return ui.HelpLine("esc", "close filters", "q", "quit")
	case confirmMode, choiceMode:
		return ""
	}
	var keysAndLabels []string
	selection, _ := m.current().selection()
	for _, action := range m.current().spec.Actions {
		if label, _ := action.LabelOf(selection); label != "" && action.Takes == "" {
			keysAndLabels = append(keysAndLabels, action.Key, label)
		}
	}
	if len(m.current().facets) > 0 {
		keysAndLabels = append(keysAndLabels, "f", "filters")
	}
	if len(m.tabs[m.currentTab()].boards) > 1 {
		keysAndLabels = append(keysAndLabels, "←/→", "section")
	}
	return ui.HelpLine(append(keysAndLabels, "r", "refresh", "q", "quit")...)
}

func (m *Model) tabBar() string {
	tabs := make([]string, len(m.tabs))
	for index, shown := range m.tabs {
		if index == m.currentTab() {
			tabs[index] = ui.SelectedStyle.Render(" " + shown.title + " ")
		} else {
			tabs[index] = ui.DimStyle.Render(" " + shown.title + " ")
		}
	}
	return strings.Join(tabs, " ") + "  " + ui.HelpLine("tab", "next")
}

func (m *Model) View() string {
	if len(m.screens) > 0 {
		return m.viewTopScreen()
	}
	lines := m.aboveLines(m.currentTab())
	lines = append(lines, m.renderPanes(m.panesOf(m.currentTab()))...)
	status, help := m.statusLine(m.current()), m.help()
	if screen := m.current().screen; screen != nil {
		status, help = m.screenStatusLine(m.current(), screen), m.paneScreenHelp(screen)
	}
	lines = append(lines, m.bottomLines(status, help)...)
	return strings.Join(lines, "\n")
}

// bottomLines are the status line and the help line, cut to the width, that every board and
// screen ends with.
func (m *Model) bottomLines(status, help string) []string {
	return []string{ansi.Truncate(status, m.width, "…"), ansi.Truncate(help, m.width, "…")}
}

// screenStatusLine is the status line under a screen: what the board's status line says first,
// and otherwise the screen's own position, dim.
func (m *Model) screenStatusLine(board *boardState, screen Screen) string {
	if line, found := m.urgentStatus(board); found {
		return line
	}
	if status := screen.Status(); status != "" {
		return ui.DimStyle.Render(status)
	}
	return ""
}

// screenHelp is the help line under a screen, empty while a question or choice waits for its
// answer, as on a board.
func (m *Model) screenHelp(screen Screen) string {
	if m.asking() {
		return ""
	}
	return ui.HelpLine(slices.Concat(screen.Help(), []string{"esc", "back"})...)
}

// paneScreenHelp is the help line under a focused screen pane: the screen's keys and then the
// keys the host handles for a pane that is not typing, as a table board's help ends.
func (m *Model) paneScreenHelp(screen Screen) string {
	if m.asking() {
		return ""
	}
	keys := screen.Help()
	if !screenTyping(screen) {
		if len(m.tabs[m.currentTab()].boards) > 1 {
			keys = slices.Concat(keys, []string{"←/→", "section"})
		}
		keys = slices.Concat(keys, []string{"q", "quit"})
	}
	return ui.HelpLine(keys...)
}

// fitLines splits what a screen drew into exactly height lines, each cut to the width, so that
// a screen never has to pad or truncate.
func fitLines(text string, width, height int) []string {
	lines := strings.Split(text, "\n")
	lines = lines[:min(len(lines), height)]
	for index, line := range lines {
		lines[index] = ansi.Truncate(line, width, "…")
	}
	for len(lines) < height {
		lines = append(lines, "")
	}
	return lines
}

// viewTopScreen draws the top screen with the same two bottom lines as a board, or with an open
// menu choice below a shorter screen.
func (m *Model) viewTopScreen() string {
	top := len(m.screens) - 1
	screen := m.screens[top]
	if m.menuOpen() {
		menu := m.menuView()
		height := max(m.height-lipgloss.Height(menu), 1)
		return strings.Join(append(fitLines(screen.View(m.width, height), m.width, height), menu), "\n")
	}
	height := max(m.height-linesBelowPanes, 1)
	lines := append(fitLines(screen.View(m.width, height), m.width, height),
		m.bottomLines(m.screenStatusLine(m.boards[m.screenBoards[top]], screen), m.screenHelp(screen))...)
	return strings.Join(lines, "\n")
}

// maxNumberedOptions is how many options without a key a choice can number.
const maxNumberedOptions = 9

// keyedOption is an option of a choice with the key that picks it.
type keyedOption struct {
	key   string
	label string
}

// shownOptions are the options a status-line choice shows, in their order, each with the key
// that picks it. An option with an unusable key is numbered like one without a key.
func (choice *Choice) shownOptions() []keyedOption {
	held := map[string]bool{"esc": true}
	shown := make([]keyedOption, len(choice.Options))
	for index, option := range choice.Options {
		shown[index].label = option.Label
		if option.Key != "" && !held[option.Key] {
			held[option.Key] = true
			shown[index].key = option.Key
		}
	}
	nextNumber := 1
	for index := range shown {
		if shown[index].key != "" {
			continue
		}
		for held[strconv.Itoa(nextNumber)] {
			nextNumber++
		}
		if nextNumber > maxNumberedOptions {
			break
		}
		shown[index].key = strconv.Itoa(nextNumber)
		nextNumber++
	}
	return slices.DeleteFunc(shown, func(option keyedOption) bool { return option.key == "" })
}

// line is the status line of a pending choice: the question, the options with their keys and
// the current one in bold, and how to cancel.
func (choice *Choice) line() string {
	options := choice.shownOptions()
	labels := make([]string, len(options))
	for index, option := range options {
		label := option.label
		if label == choice.Current {
			label = ui.BoldStyle.Render(label)
		}
		labels[index] = ui.KeyStyle.Render(option.key) + " " + label
	}
	return ui.KeyStyle.Render(choice.Question) + "  " + strings.Join(labels, "  ") + "  " + ui.HelpLine("esc", "cancel")
}
