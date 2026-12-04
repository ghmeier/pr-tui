package watcher

import (
	"fmt"
	"slices"
	"strings"
	"sync/atomic"
	"time"

	"github.com/ghmeier/pr-tui/internal/plugin"
	"github.com/ghmeier/pr-tui/internal/ui"
	"github.com/ghmeier/pr-tui/plugins/pullrequests"
)

// The actions a suggestion can be for. Both stay the person's to take, with the pull request
// board's own keys.
const (
	actionReady = "ready"
	actionMerge = "merge"
)

// suggestionMark is what a pull request shows in its State column while the watcher suggests
// something for it.
const suggestionMark = "💡"

// suggestion is the watcher's advice to mark a pull request ready or to merge it.
type suggestion struct {
	url    string
	label  string
	action string
	reason string
	madeAt time.Time
}

// summary is the one line the board shows for the suggestion.
func (advice suggestion) summary() string {
	return fmt.Sprintf("Suggests: %s — %s", advice.actionText(), advice.reason)
}

func (advice suggestion) actionText() string {
	if advice.action == actionReady {
		return "mark ready"
	}
	return "merge"
}

// suggestionBook holds the current suggestions, newest first. Only the update loop changes it,
// so it needs no lock; the board's load runs on another goroutine and reads a snapshot, which is
// never changed after it is stored.
type suggestionBook struct {
	snapshot atomic.Pointer[[]suggestion]
}

func (book *suggestionBook) all() []suggestion {
	if current := book.snapshot.Load(); current != nil {
		return *current
	}
	return nil
}

func (book *suggestionBook) store(suggestions []suggestion) {
	book.snapshot.Store(&suggestions)
}

// has says whether there is a suggestion for the pull request.
func (book *suggestionBook) has(url string) bool {
	return slices.ContainsFunc(book.all(), func(advice suggestion) bool { return advice.url == url })
}

// put records the suggestion, replacing the one for the same pull request and action.
func (book *suggestionBook) put(advice suggestion) {
	book.remove(advice.url, advice.action)
	book.store(append([]suggestion{advice}, book.all()...))
}

func (book *suggestionBook) remove(url, action string) {
	book.store(slices.DeleteFunc(slices.Clone(book.all()), func(advice suggestion) bool {
		return advice.url == url && advice.action == action
	}))
}

// clearMadeBefore drops the pull request's suggestions that were made before the time, because
// something happened to the pull request since. It reports whether any was dropped.
func (book *suggestionBook) clearMadeBefore(url string, changedAt time.Time) bool {
	before := len(book.all())
	book.store(slices.DeleteFunc(slices.Clone(book.all()), func(advice suggestion) bool {
		return advice.url == url && !advice.madeAt.After(changedAt)
	}))
	return len(book.all()) != before
}

type suggestInput struct {
	PullRequest string `json:"pull_request" jsonschema:"the pull request's URL, as list_pull_requests reports it"`
	Action      string `json:"action" jsonschema:"ready to suggest marking a draft ready for review, or merge to suggest merging it"`
	Reason      string `json:"reason" jsonschema:"one sentence on why the person should do it"`
}

// suggestTool records advice for the person, who acts on it with the pull request board's keys.
func suggestTool(book *suggestionBook, tiers []string, publish func(events ...plugin.Event), now func() time.Time) plugin.Tool {
	return plugin.Tool{
		Name:        "suggest",
		Description: "Suggests that the person mark a pull request ready for review, or merge it. You cannot do either yourself. The suggestion shows on the Watcher board and as a mark on the pull request, and clears itself when the pull request changes. A new suggestion for the same pull request and action replaces the old one.",
		Input:       suggestInput{},
		Run: func(call plugin.ToolCall) plugin.ToolResult {
			input := call.Arguments.(suggestInput)
			if input.Action != actionReady && input.Action != actionMerge {
				return plugin.ToolError(fmt.Errorf("action must be %q or %q, not %q", actionReady, actionMerge, input.Action))
			}
			reason := strings.TrimSpace(input.Reason)
			if reason == "" {
				return plugin.ToolError(fmt.Errorf("reason is required: say in one sentence why the person should do it"))
			}
			for _, toolRow := range call.Rows(pullrequests.BoardName) {
				row := toolRow.Row.(pullrequests.Row)
				pullRequest := row.PullRequest
				if pullRequest.URL != input.PullRequest {
					continue
				}
				label := fmt.Sprintf("%s #%d", pullRequest.Repository.Name, pullRequest.Number)
				if !inTiers(row, tiers) {
					return plugin.ToolError(fmt.Errorf("%s is outside [%s] tiers, so the watcher does not suggest for it", label, pluginName))
				}
				advice := suggestion{url: pullRequest.URL, label: label, action: input.Action, reason: reason, madeAt: now()}
				book.put(advice)
				publish(plugin.Event{Board: pluginName, RowKey: advice.url, Kind: eventSuggested, Summary: advice.label + ": " + advice.summary()})
				return plugin.ToolResult{Value: "ok"}
			}
			return plugin.ToolError(fmt.Errorf("%q is not a pull request on the board; list_pull_requests has the open ones", input.PullRequest))
		},
	}
}

// suggestionColumn draws the mark within the pull request board's State column.
func suggestionColumn(book *suggestionBook) plugin.Column {
	return plugin.Column{
		Header: "Suggestion",
		Within: pullrequests.StateColumn,
		Cell: func(row plugin.Row, _ any) []ui.Segment {
			if book.has(row.Key()) {
				return ui.PlainSegments(suggestionMark)
			}
			return nil
		},
	}
}

// changesBoard clears the suggestions that a pull request event outdates, and says whether the
// Watcher board has something new to show: a finished turn, a new suggestion, or a cleared one.
// A pull request that leaves the board reports an event too, so its suggestions go as well.
func changesBoard(book *suggestionBook, events []plugin.Event) bool {
	changed := false
	for _, event := range events {
		switch {
		case event.Board == pluginName:
			changed = changed || event.Kind == eventTurn || event.Kind == eventFailed || event.Kind == eventSuggested
		case event.Board == pullrequests.BoardName && event.RowKey != "":
			changed = book.clearMadeBefore(event.RowKey, event.Time) || changed
		}
	}
	return changed
}
