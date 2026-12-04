package pullrequests

import (
	"fmt"
	"slices"
	"strings"
	"sync"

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

// changes reports what differs between a pull request's rows before and after a load. A nil
// previous is a pull request that is new to the board, and a nil current one that left it. CI
// results are not on the row, because they load after it, so ciWatcher reports those.
func changes(previous, current plugin.Row) []plugin.Event {
	switch {
	case previous == nil && current == nil:
		return nil
	case previous == nil:
		pr := current.(Row).PullRequest
		return []plugin.Event{eventAbout(pr, EventOpened, fmt.Sprintf("opened %q", pr.Title))}
	case current == nil:
		return []plugin.Event{eventAbout(previous.(Row).PullRequest, EventLeft, "merged or closed")}
	}
	before, after := previous.(Row).PullRequest, current.(Row).PullRequest
	var events []plugin.Event
	report := func(kind, text string) { events = append(events, eventAbout(after, kind, text)) }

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

func eventAbout(pr PullRequest, kind, text string) plugin.Event {
	return plugin.Event{
		Board:   BoardName,
		RowKey:  Row{PullRequest: pr}.Key(),
		Kind:    kind,
		Summary: pr.label() + ": " + text,
	}
}

// ciWatcher reports changes of CI state. The state loads in the background after the rows are
// shown, so it cannot be compared when the rows are, and it remembers the last state it saw of
// each pull request instead. The first state seen of a pull request is only remembered.
type ciWatcher struct {
	publish func(events ...plugin.Event)

	mutex sync.Mutex
	seen  map[string]CIState
}

func newCIWatcher(publish func(events ...plugin.Event)) *ciWatcher {
	return &ciWatcher{publish: publish, seen: map[string]CIState{}}
}

// observe compares the states just loaded with the ones seen before, for the pull requests that
// the load was for, and publishes what changed as one batch.
func (watcher *ciWatcher) observe(pullRequests map[string]PullRequest, states map[string]any) {
	var events []plugin.Event
	watcher.mutex.Lock()
	for url, value := range states {
		pr, wanted := pullRequests[url]
		state, isState := value.(CIState)
		if !wanted || !isState {
			continue
		}
		previous, known := watcher.seen[url]
		watcher.seen[url] = state
		switch {
		case !known || previous == state:
		case state == CIStateFailing:
			events = append(events, eventAbout(pr, EventCIFailed, "CI failed"))
		case state == CIStatePassing:
			events = append(events, eventAbout(pr, EventCIPassed, "CI passed"))
		}
	}
	watcher.mutex.Unlock()
	slices.SortFunc(events, func(first, second plugin.Event) int { return strings.Compare(first.RowKey, second.RowKey) })
	watcher.publish(events...)
}

// watchCIStates makes each of the fetches report what changed in the CI state it loaded.
func (watcher *ciWatcher) watchCIStates(fetches []plugin.Fetch, rows []plugin.Row) []plugin.Fetch {
	pullRequests := make(map[string]PullRequest, len(rows))
	for _, row := range rows {
		pullRequests[row.Key()] = row.(Row).PullRequest
	}
	watched := make([]plugin.Fetch, len(fetches))
	for index, fetch := range fetches {
		watched[index] = func() (map[string]any, error) {
			states, err := fetch()
			if err == nil {
				watcher.observe(pullRequests, states)
			}
			return states, err
		}
	}
	return watched
}
