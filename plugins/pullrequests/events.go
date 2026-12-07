package pullrequests

import (
	"fmt"
	"slices"
	"strings"
	"time"

	tea "github.com/charmbracelet/bubbletea"

	"github.com/ghmeier/pr-tui/internal/plugin"
)

// The kinds of event the board reports, for plugins that subscribe to them. A pull request that
// leaves the board was merged or closed, and the board reports a "left" event without knowing
// which. It reports one of EventMerged or EventClosed after that, once the provider says.
const (
	EventOpened            = "opened"
	EventLeft              = "left"
	EventMerged            = "merged"
	EventClosed            = "closed"
	EventCIFailed          = "ci_failed"
	EventCIPassed          = "ci_passed"
	EventApproved          = "approved"
	EventChangesRequested  = "changes_requested"
	EventConflict          = "conflict"
	EventConflictResolved  = "conflict_resolved"
	EventReadyForReview    = "ready_for_review"
	EventConvertedToDraft  = "converted_to_draft"
	EventReviewRequested   = "review_requested"
	EventAutoMergeEnabled  = "auto_merge_enabled"
	EventAutoMergeDisabled = "auto_merge_disabled"
	EventCommented         = "commented"
	EventReviewed          = "reviewed"
	EventPushed            = "pushed"
)

// pullRequestChanges reports what differs between a pull request's rows before and after a load. A nil
// previous is a pull request that is new to the board, and a nil current one that left it. CI
// results are not on the row, because they load after it, so the State column reports those.
func pullRequestChanges(previous, current plugin.Row) []plugin.Event {
	switch {
	case previous == nil && current == nil:
		return nil
	case previous == nil:
		row := current.(Row)
		return []plugin.Event{eventAbout(row, EventOpened, fmt.Sprintf("opened %q", row.PullRequest.Title))}
	case current == nil:
		return []plugin.Event{eventAbout(previous.(Row), EventLeft, "merged or closed")}
	}
	currentRow := current.(Row)
	before, after := previous.(Row).PullRequest, currentRow.PullRequest
	var events []plugin.Event
	report := func(kind, text string) { events = append(events, eventAbout(currentRow, kind, text)) }

	if before.ReviewDecision != after.ReviewDecision {
		switch after.ReviewDecision {
		case ReviewDecisionApproved:
			report(EventApproved, "approved")
		case ReviewDecisionChangesRequested:
			report(EventChangesRequested, "changes requested")
		}
	}
	if !before.HasConflicts && after.HasConflicts {
		report(EventConflict, "has merge conflicts")
	}
	if before.HasConflicts && !after.HasConflicts {
		report(EventConflictResolved, "merge conflicts resolved")
	}
	if before.IsDraft && !after.IsDraft {
		report(EventReadyForReview, "ready for review")
	}
	if !before.IsDraft && after.IsDraft {
		report(EventConvertedToDraft, "converted to draft")
	}
	if requested := newReviewers(before, after); len(requested) > 0 {
		report(EventReviewRequested, "review requested from "+strings.Join(requested, ", "))
	}
	if !before.AutoMerge && after.AutoMerge {
		report(EventAutoMergeEnabled, "auto-merge enabled")
	}
	if before.AutoMerge && !after.AutoMerge {
		report(EventAutoMergeDisabled, "auto-merge disabled")
	}
	for _, entry := range newActivity(before, after) {
		report(entry.kind(), entry.Author+" "+entry.verb())
	}
	if before.HeadCommit != after.HeadCommit && before.HeadCommit != "" && after.HeadCommit != "" {
		report(EventPushed, "new commits pushed")
	}
	return events
}

// newActivity is the comments and reviews by people that were written after the newest one the
// previous version of the pull request had. Bots are left out because they comment on every push.
func newActivity(before, after PullRequest) []Activity {
	var newest time.Time
	for _, entry := range before.RecentActivity {
		if entry.Time.After(newest) {
			newest = entry.Time
		}
	}
	var added []Activity
	for _, entry := range after.RecentActivity {
		if entry.Time.After(newest) && !entry.IsBot {
			added = append(added, entry)
		}
	}
	return added
}

func (entry Activity) kind() string {
	if entry.Review == ReviewStateNone {
		return EventCommented
	}
	return EventReviewed
}

func (entry Activity) verb() string {
	switch entry.Review {
	case ReviewStateApproved:
		return "approved"
	case ReviewStateChangesRequested:
		return "requested changes"
	case ReviewStateCommented:
		return "reviewed"
	}
	return "commented"
}

// newReviewers are the people and teams that a review is requested from after a change and was not
// before it.
func newReviewers(before, after PullRequest) []string {
	var added []string
	for _, login := range after.RequestedUsers {
		if !slices.Contains(before.RequestedUsers, login) {
			added = append(added, login)
		}
	}
	for _, slug := range after.RequestedTeams {
		if !slices.Contains(before.RequestedTeams, slug) {
			added = append(added, slug)
		}
	}
	return added
}

func eventAbout(row Row, kind, text string) plugin.Event {
	return plugin.Event{
		Board:   BoardName,
		RowKey:  row.Key(),
		Kind:    kind,
		Summary: row.PullRequest.label() + ": " + text,
		Row:     row,
	}
}

// reportHowPullRequestsLeft looks up each pull request that left the board and publishes whether it
// was merged or closed. The lookup is slow, so it runs in the returned command; a pull request
// that cannot be looked up, or that is open again, is not reported.
func reportHowPullRequestsLeft(host *plugin.Host, provider Provider) func(events []plugin.Event) tea.Cmd {
	return func(events []plugin.Event) tea.Cmd {
		var commands []tea.Cmd
		for _, event := range events {
			row, isRow := event.Row.(Row)
			if event.Board != BoardName || event.Kind != EventLeft || !isRow {
				continue
			}
			commands = append(commands, func() tea.Msg {
				current, open, err := provider.PullRequest(row.PullRequest)
				if err != nil || open {
					return nil
				}
				row.PullRequest = current
				outcome := EventClosed
				if current.Merged {
					outcome = EventMerged
				}
				host.Publish(eventAbout(row, outcome, outcome))
				return nil
			})
		}
		return tea.Batch(commands...)
	}
}

// ciStateChanges reports a pull request whose checks started failing or started passing. The
// state loads after the row, so it is compared as column data rather than with the rows.
func ciStateChanges(row plugin.Row, previous, current any) []plugin.Event {
	before, _ := previous.(CIState)
	after, isState := current.(CIState)
	if !isState || before == after {
		return nil
	}
	switch after {
	case CIStateFailing:
		return []plugin.Event{eventAbout(row.(Row), EventCIFailed, "CI failed")}
	case CIStatePassing:
		return []plugin.Event{eventAbout(row.(Row), EventCIPassed, "CI passed")}
	}
	return nil
}
