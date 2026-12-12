package watcher

import (
	"time"

	"github.com/ghmeier/pr-tui/internal/plugin"
	"github.com/ghmeier/pr-tui/internal/ui"
)

// BoardName is the name of the board of suggestions, for plugins that add to it.
const BoardName = pluginName

// chatBoardName is the name of the board whose pane is the chat.
const chatBoardName = pluginName + "_chat"

// tabTitle is the title of the tab that the chat and the suggestions share.
const tabTitle = "Watcher"

// The sections of the board, which Board.Section ranks from first to last.
const (
	sectionPause = iota
	sectionSuggestions
)

// suggestionRow is a suggestion as a row of the board.
type suggestionRow struct{ suggestion }

func (row suggestionRow) Key() string { return "suggestion-" + row.action + "-" + row.url }

// pausedRow is the single row that says waking is paused. The board has no status of its own for
// it, and a row stays in view until the person resumes.
type pausedRow struct{ since time.Time }

func (pausedRow) Key() string { return "paused" }

// watcherBoard is what the Watcher tab shows: the suggestions board, which also says whether waking is
// paused, and beside it the chat, the conversation with the watcher.
type watcherBoard struct {
	loop        *turnLoop
	suggestions *suggestionBook
	// readOnly says whether the named tool only reads, so the chat can leave out its calls.
	readOnly func(name string) bool
}

// load lists the rows. It runs on a background goroutine, which is why the suggestions are locked.
func (board *watcherBoard) load() ([]plugin.Row, error) {
	var rows []plugin.Row
	if paused, since := board.loop.pauseState(); paused {
		rows = append(rows, pausedRow{since: since})
	}
	for _, advice := range board.suggestions.all() {
		rows = append(rows, suggestionRow{advice})
	}
	return rows, nil
}

func section(row plugin.Row) int {
	switch row.(type) {
	case pausedRow:
		return sectionPause
	}
	return sectionSuggestions
}

// chatSpec is the chat pane, which takes two thirds of the tab's width.
func (board *watcherBoard) chatSpec() plugin.Board {
	return plugin.Board{
		Name:   chatBoardName,
		Title:  "Chat",
		Tab:    tabTitle,
		Weight: 2,
		Screen: func(selection plugin.Selection) plugin.Screen {
			return newChatScreen(selection, board.loop, board.readOnly)
		},
	}
}

// suggestionsSpec is the board of suggestions, which takes one third of the tab's width.
func (board *watcherBoard) suggestionsSpec() plugin.Board {
	return plugin.Board{
		Name:    BoardName,
		Title:   "Suggestions",
		Tab:     tabTitle,
		Weight:  1,
		RowNoun: "suggestions",
		Load:    board.load,
		Section: section,
		Columns: []plugin.Column{
			{Header: "Time", Cell: func(row plugin.Row, _ any) []ui.Segment {
				return ui.PlainSegments(timeOf(row).Local().Format("15:04:05"))
			}},
			{Header: "Pull request", MaxWidth: 40, Cell: func(row plugin.Row, _ any) []ui.Segment {
				if row, isSuggestion := row.(suggestionRow); isSuggestion {
					return ui.PlainSegments(row.label)
				}
				return nil
			}},
			{Header: "Summary", Wrap: true, Cell: func(row plugin.Row, _ any) []ui.Segment {
				if row, isSuggestion := row.(suggestionRow); isSuggestion {
					return ui.PlainSegments(row.summary())
				}
				return ui.PlainSegments("Paused: events keep queueing and no turn starts. Press p to resume.")
			}},
		},
		Actions: []plugin.Action{
			{Key: "enter", Label: "view", Run: board.view},
			{Key: "p", WithoutRow: true, Label: "pause / resume", Run: func(plugin.Selection) plugin.Effect {
				if board.loop.togglePause() {
					return plugin.Effect{Notice: "Watcher paused", Refresh: true}
				}
				return plugin.Effect{Notice: "Watcher resumed", Refresh: true, Then: wakeChat}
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
	case suggestionRow:
		return row.madeAt
	case pausedRow:
		return row.since
	}
	return time.Time{}
}

// view opens the screen for a suggestion. The paused row has nothing more to show, and
// an empty board has no row.
func (board *watcherBoard) view(selection plugin.Selection) plugin.Effect {
	switch row := selection.Row.(type) {
	case suggestionRow:
		return plugin.Effect{Screen: newDetailScreen(selection, suggestionDetail([]suggestion{row.suggestion}))}
	}
	return plugin.Effect{}
}
