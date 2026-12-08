package pullrequests

import (
	"errors"
	"fmt"
	"sync"

	"github.com/ghmeier/pr-tui/internal/plugin"
)

// timelineEvent is the event for something that happened on a pull request, or false for an item
// that the board does not report.
func timelineEvent(item TimelineItem) (plugin.Event, bool) {
	var kind, verb string
	switch item.Kind {
	case TimelineComment:
		kind, verb = EventCommented, "commented"
	case TimelineReview:
		kind, verb = EventReviewed, reviewVerb(item.Review)
	case TimelineReadyForReview:
		kind, verb = EventReadyForReview, "marked it ready for review"
	case TimelineConvertedToDraft:
		kind, verb = EventConvertedToDraft, "converted it to a draft"
	case TimelineReviewRequested:
		kind, verb = EventReviewRequested, "requested a review"
		if item.Subject != "" {
			verb += " from " + item.Subject
		}
	case TimelineAutoMergeEnabled:
		kind, verb = EventAutoMergeEnabled, "enabled auto-merge"
	case TimelineAutoMergeDisabled:
		kind, verb = EventAutoMergeDisabled, "disabled auto-merge"
	default:
		return plugin.Event{}, false
	}
	pullRequest := PullRequest{Repository: item.Repository, Number: item.Number}
	return plugin.Event{
		ID:      item.ID,
		Actor:   item.Actor,
		Board:   BoardName,
		RowKey:  item.PullRequest,
		Kind:    kind,
		Summary: fmt.Sprintf("%s: %s %s", pullRequest.label(), item.Actor, verb),
		Time:    item.Time,
	}, true
}

func reviewVerb(state ReviewState) string {
	switch state {
	case ReviewStateApproved:
		return "approved"
	case ReviewStateChangesRequested:
		return "requested changes"
	}
	return "reviewed"
}

// pollTimeline lists what happened on the open pull requests of every repository the board loads.
// It runs on a background goroutine, so it reads nothing from the board. Bots comment on every
// push, so what they do is left out. The repositories are listed at the same time, and the events
// keep the order of the repositories. A repository that cannot be listed does not hold back the
// others: its failure, named by the repository, comes back beside their events.
func (board *pullRequestBoard) pollTimeline() ([]plugin.Event, error) {
	repositories := board.provider.Repositories()
	// Each goroutine writes only its own element, so no lock is needed before the wait.
	listed := make([][]TimelineItem, len(repositories))
	failures := make([]error, len(repositories))
	var group sync.WaitGroup
	for index, repository := range repositories {
		group.Go(func() {
			var err error
			if listed[index], err = board.provider.Timeline(repository); err != nil {
				failures[index] = fmt.Errorf("%s: %w", repository.FullName(), err)
			}
		})
	}
	group.Wait()
	var events []plugin.Event
	for _, items := range listed {
		for _, item := range items {
			if event, reported := timelineEvent(item); reported && !item.ActorIsBot {
				events = append(events, event)
			}
		}
	}
	return events, errors.Join(failures...)
}
