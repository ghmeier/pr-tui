package pullrequests

import (
	"fmt"

	tea "github.com/charmbracelet/bubbletea"

	"github.com/ghmeier/pr-tui/internal/plugin"
)

// key picks the event in the choice of review kinds.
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

// review starts a review of the pull request. GitHub refuses approving or requesting changes
// on one's own pull request, so there the only choice is a comment review and none is asked.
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

// writeReviewBody opens the editor on the body written last time, which is kept until a review
// is submitted so that declining or a failure does not lose it.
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

// newestCommit is the head commit of the latest comment that has one. Comments written against
// different commits can wait in one review, and GitHub takes a single commit for a review, so the
// latest is used.
func newestCommit(drafts []DraftComment) string {
	for index := len(drafts) - 1; index >= 0; index-- {
		if drafts[index].Commit != "" {
			return drafts[index].Commit
		}
	}
	return ""
}

// refusal says why GitHub would reject the review, or is empty when it would accept it.
func (review Review) refusal() string {
	switch {
	case review.Event == ReviewEventRequestChanges && review.Body == "":
		return "A review that requests changes needs a body."
	case review.Event == ReviewEventComment && review.Body == "" && len(review.Comments) == 0:
		return "A comment review needs a body or pending comments."
	}
	return ""
}

// submitReview takes the review as it was when the body was written. Only the drafts that were
// sent are removed on success, because the reviewer can add more while the submission runs.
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
