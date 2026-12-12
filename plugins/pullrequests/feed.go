package pullrequests

import (
	"errors"
	"fmt"
	"sync"

	"github.com/ghmeier/pr-tui/internal/plugin"
)

func timelineEvent(item TimelineItem) (plugin.Event, bool) {
	var kind, verb string
	switch item.Kind {
	case TimelineComment:
		kind, verb = EventCommented, "commented"
	case TimelineDiffComment:
		kind, verb = EventCommented, "commented on the diff"
	case TimelineDiffReply:
		kind, verb = EventCommented, "replied on the diff"
	case TimelineReview:
		kind, verb = EventReviewed, item.Review.label()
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
		Summary: fmt.Sprintf("%s: %s %s", pullRequest.Label(), item.Actor, verb),
		Time:    item.Time,
	}, true
}

func (board *pullRequestBoard) pollTimeline() ([]plugin.Event, error) {
	repositories := board.provider.Repositories()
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
