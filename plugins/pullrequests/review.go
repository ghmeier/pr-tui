package pullrequests

import (
	"fmt"

	tea "github.com/charmbracelet/bubbletea"

	"github.com/ghmeier/pr-tui/internal/plugin"
)

func (event ReviewEvent) key() string {
	switch event {
	case ReviewEventRequestChanges:
		return "r"
	case ReviewEventComment:
		return "c"
	}
	return "a"
}

func (event ReviewEvent) label() string {
	switch event {
	case ReviewEventRequestChanges:
		return "request changes"
	case ReviewEventComment:
		return "comment"
	}
	return "approve"
}

var reviewEvents = []ReviewEvent{ReviewEventApprove, ReviewEventRequestChanges, ReviewEventComment}

func (board *pullRequestBoard) review(selection plugin.Selection) plugin.Effect {
	row := selection.Row.(Row)
	pr := row.PullRequest
	if pr.Author == row.Viewer {
		return board.writeReviewBody(selection, ReviewEventComment)
	}
	options := make([]plugin.ChoiceOption, len(reviewEvents))
	for index, event := range reviewEvents {
		options[index] = plugin.ChoiceOption{Key: event.key(), Label: event.label()}
	}
	return plugin.Effect{Choice: &plugin.Choice{
		Question: "Review " + pr.Label(),
		Options:  options,
		Pick: func(option string) plugin.Effect {
			for _, event := range reviewEvents {
				if event.label() == option {
					return board.writeReviewBody(selection, event)
				}
			}
			return plugin.Effect{}
		},
	}}
}

func (board *pullRequestBoard) writeReviewBody(selection plugin.Selection, event ReviewEvent) plugin.Effect {
	pr := pullRequestOf(selection)
	return plugin.Effect{Edit: &plugin.Edit{
		Text: board.reviews.body(pr.URL),
		Done: func(body string) tea.Cmd {
			board.reviews.setBody(pr.URL, body)
			drafts := board.reviews.drafts(pr.URL)
			review := Review{Event: event, Body: body, Comments: drafts, Commit: newestCommit(drafts)}
			if refusal := review.refusal(); refusal != "" {
				return selection.Run(plugin.Effect{Notice: refusal})
			}
			return selection.Run(board.submitReview(selection, review))
		},
	}}
}

func newestCommit(drafts []DraftComment) string {
	for index := len(drafts) - 1; index >= 0; index-- {
		if drafts[index].Commit != "" {
			return drafts[index].Commit
		}
	}
	return ""
}

func (review Review) refusal() string {
	switch {
	case review.Event == ReviewEventRequestChanges && review.Body == "":
		return "A review that requests changes needs a body."
	case review.Event == ReviewEventComment && review.Body == "" && len(review.Comments) == 0:
		return "A comment review needs a body or pending comments."
	}
	return ""
}

func (board *pullRequestBoard) submitReview(selection plugin.Selection, review Review) plugin.Effect {
	pr := pullRequestOf(selection)
	return plugin.Effect{
		Confirm: review.question(pr),
		Notice:  "Submitting review of " + pr.Label() + "…",
		Command: func() error {
			if !board.reviews.beginSubmission(pr.URL) {
				return fmt.Errorf("a review of %s is already being submitted", pr.Label())
			}
			defer board.reviews.endSubmission(pr.URL)
			if err := board.provider.SubmitReview(pr, review); err != nil {
				return err
			}
			board.reviews.submitted(pr.URL, review)
			return nil
		},
		RefreshRow: selection.Row,
		After:      board.pollTimelineSoon(),
	}
}

func (review Review) question(pr PullRequest) string {
	question := "Submit review of " + pr.Label() + ": " + review.Event.label()
	switch len(review.Comments) {
	case 0:
	case 1:
		question += ", with 1 pending comment"
	default:
		question += fmt.Sprintf(", with %d pending comments", len(review.Comments))
	}
	return question + "?"
}
