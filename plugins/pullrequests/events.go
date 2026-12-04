package pullrequests

import (
	"fmt"
	"slices"
	"strings"

	"github.com/ghmeier/pr-tui/internal/plugin"
)

// The kinds of event the board reports, for plugins that subscribe to them. A pull request that
// leaves the board was merged or closed; the board cannot tell which.
const (
	EventOpened            = "opened"
	EventLeft              = "left"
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
	return events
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
