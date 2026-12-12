package watcher

import (
	"time"

	"github.com/ghmeier/pr-tui/internal/plugin"
	"github.com/ghmeier/pr-tui/internal/ui"
)

const BoardName = pluginName

const chatBoardName = pluginName + "_chat"

const tabTitle = "Watcher"

const (
	sectionPause = iota
	sectionSuggestions
)

type suggestionRow struct{ suggestion }

func (row suggestionRow) Key() string { return "suggestion-" + row.action + "-" + row.url }

type pausedRow struct{ since time.Time }

func (pausedRow) Key() string { return "paused" }

type watcherBoard struct {
	loop        *turnLoop
	suggestions *suggestionBook
	readOnly    func(name string) bool
}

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

func (board *watcherBoard) view(selection plugin.Selection) plugin.Effect {
	switch row := selection.Row.(type) {
	case suggestionRow:
		return plugin.Effect{Screen: newDetailScreen(selection, suggestionDetail([]suggestion{row.suggestion}))}
	}
	return plugin.Effect{}
}
