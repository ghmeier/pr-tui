package watcher

import (
	"strconv"
	"time"

	tea "github.com/charmbracelet/bubbletea"

	"github.com/ghmeier/pr-tui/internal/plugin"
	"github.com/ghmeier/pr-tui/internal/ui"
)

// BoardName is the name of the Watcher board, for plugins that add to it.
const BoardName = pluginName

// The sections of the board, which Board.Section ranks from first to last.
const (
	sectionPause = iota
	sectionSuggestions
	sectionTurns
)

// turnRow is a finished turn as a row of the board.
type turnRow struct{ turn }

func (row turnRow) Key() string { return "turn-" + strconv.Itoa(row.sequence) }

// suggestionRow is a suggestion as a row of the board.
type suggestionRow struct{ suggestion }

func (row suggestionRow) Key() string { return "suggestion-" + row.action + "-" + row.url }

// pausedRow is the single row that says waking is paused. The board has no status of its own for
// it, and a row stays in view until the person resumes.
type pausedRow struct{ since time.Time }

func (pausedRow) Key() string { return "paused" }

// watcherBoard is what the Watcher board shows: the turns of the loop and the suggestions.
type watcherBoard struct {
	loop        *turnLoop
	suggestions *suggestionBook
}

// load lists the rows. It runs on a background goroutine, which is why the loop's own history is
// locked and the suggestions are read from a snapshot.
func (board *watcherBoard) load() ([]plugin.Row, error) {
	var rows []plugin.Row
	if paused, since := board.loop.pauseState(); paused {
		rows = append(rows, pausedRow{since: since})
	}
	for _, advice := range board.suggestions.all() {
		rows = append(rows, suggestionRow{advice})
	}
	for _, finished := range board.loop.turns() {
		rows = append(rows, turnRow{finished})
	}
	return rows, nil
}

func section(row plugin.Row) int {
	switch row.(type) {
	case pausedRow:
		return sectionPause
	case suggestionRow:
		return sectionSuggestions
	}
	return sectionTurns
}

func (board *watcherBoard) spec() plugin.Board {
	return plugin.Board{
		Name:    BoardName,
		Title:   "Watcher",
		RowNoun: "turns and suggestions",
		Load:    board.load,
		Section: section,
		Columns: []plugin.Column{
			{Header: "Time", Cell: func(row plugin.Row, _ any) []ui.Segment {
				return ui.PlainSegments(timeOf(row).Local().Format("15:04:05"))
			}},
			{Header: "Woken by", MaxWidth: 40, Cell: func(row plugin.Row, _ any) []ui.Segment {
				switch row := row.(type) {
				case turnRow:
					return ui.PlainSegments(row.wokenBy)
				case suggestionRow:
					return ui.PlainSegments(row.label)
				}
				return ui.PlainSegments(userKind)
			}},
			{Header: "Summary", Flexible: true, Cell: func(row plugin.Row, _ any) []ui.Segment {
				switch row := row.(type) {
				case turnRow:
					return ui.PlainSegments(row.summary())
				case suggestionRow:
					return ui.PlainSegments(row.summary())
				}
				return ui.PlainSegments("Paused: events keep queueing and no turn starts. Press p to resume.")
			}},
		},
		Actions: []plugin.Action{
			{Key: "enter", Label: "view", Run: func(selection plugin.Selection) plugin.Effect {
				return board.view(selection)
			}},
			{Key: "c", WithoutRow: true, Label: "message watcher", Run: func(selection plugin.Selection) plugin.Effect {
				return board.writeMessage(selection)
			}},
			{Key: "p", WithoutRow: true, Label: "pause / resume", Run: func(plugin.Selection) plugin.Effect {
				if board.loop.togglePause() {
					return plugin.Effect{Notice: "Watcher paused", Refresh: true}
				}
				return plugin.Effect{Notice: "Watcher resumed", Refresh: true}
			}},
			{Key: "x", Label: "dismiss", Applies: func(selection plugin.Selection) bool {
				_, isSuggestion := selection.Row.(suggestionRow)
				return isSuggestion
			}, Run: func(selection plugin.Selection) plugin.Effect {
				advice := selection.Row.(suggestionRow)
				board.suggestions.remove(advice.url, advice.action)
				return plugin.Effect{Notice: "Suggestion dismissed", Refresh: true}
			}},
		},
	}
}

func timeOf(row plugin.Row) time.Time {
	switch row := row.(type) {
	case turnRow:
		return row.started
	case suggestionRow:
		return row.madeAt
	case pausedRow:
		return row.since
	}
	return time.Time{}
}

// view opens the screen for a turn or a suggestion. The paused row has nothing more to show, and
// an empty board has no row.
func (board *watcherBoard) view(selection plugin.Selection) plugin.Effect {
	switch row := selection.Row.(type) {
	case turnRow:
		return plugin.Effect{Screen: newDetailScreen(selection, turnDetail(row.turn))}
	case suggestionRow:
		return plugin.Effect{Screen: newDetailScreen(selection, suggestionDetail(row.suggestion))}
	}
	return plugin.Effect{}
}

// writeMessage opens the editor for something to tell the watcher. Saving nothing sends nothing.
func (board *watcherBoard) writeMessage(selection plugin.Selection) plugin.Effect {
	return plugin.Effect{Edit: &plugin.Edit{
		Done: func(text string) tea.Cmd {
			if text == "" {
				return selection.Run(plugin.Effect{Notice: "Nothing sent"})
			}
			board.loop.sendMessage(text)
			if board.loop.isPaused() {
				return selection.Run(plugin.Effect{Notice: "Message queued; the watcher is paused"})
			}
			return selection.Run(plugin.Effect{Notice: "Message sent to the watcher"})
		},
	}}
}
