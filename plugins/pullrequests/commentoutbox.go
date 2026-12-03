package pullrequests

import (
	tea "github.com/charmbracelet/bubbletea"

	"github.com/ghmeier/pr-tui/internal/plugin"
	"github.com/ghmeier/pr-tui/internal/ui"
)

const (
	postCommentOption  = "post to pull request"
	addToReviewOption  = "add to review"
	commentKeptMessage = "Comment kept; c to write it again."
)

// commentOutbox is what the screens that write comments share: the pull request and the
// selection they were opened from, and the comments that were written but not yet sent.
type commentOutbox struct {
	board       *pullRequestBoard
	pullRequest PullRequest
	// selection is what the screen was opened from, and how it hands effects to the board.
	selection plugin.Selection
	// keptComments holds the text of each comment that was written but neither sent nor added to
	// the review, such as one that failed to post or whose choice was cancelled, so that the next
	// comment on the same target starts from it.
	keptComments map[CommentTarget]string
	// awaitingOffer is the comment that was handed to another plugin's action and has not yet had
	// its command finish. The text stays in keptComments until then, so that a send that fails or
	// a choice that is cancelled does not lose it.
	awaitingOffer *awaitedOffer
}

func newCommentOutbox(board *pullRequestBoard, selection plugin.Selection) commentOutbox {
	return commentOutbox{
		board: board, pullRequest: pullRequestOf(selection), selection: selection, keptComments: map[CommentTarget]string{},
	}
}

// say shows a notice on the screen's board.
func (outbox *commentOutbox) say(notice string) tea.Cmd {
	return outbox.selection.Run(plugin.Effect{Notice: notice})
}

func (outbox *commentOutbox) editComment(text string, done func(text string) tea.Cmd) tea.Cmd {
	// A new comment means the last hand-off was cancelled, since its command never ran.
	outbox.awaitingOffer = nil
	return outbox.selection.Run(plugin.Effect{Edit: &plugin.Edit{Text: text, Done: done}})
}

// askWhere asks what to do with a comment that was just written, and keeps its text until it is
// sent or added to the review, so that cancelling does not lose it. A comment that cannot join a
// review, because addToReview is nil, is posted at once when no other plugin offers a place for
// it, because posting is then the only choice. addToReview saves the comment and returns the
// notice to show.
func (outbox *commentOutbox) askWhere(target CommentTarget, body string, addToReview func(CommentTarget, string) string) tea.Cmd {
	offered := outbox.selection.Offers(CommentKind)
	if addToReview == nil && len(offered) == 0 {
		return outbox.postComment(target, body)
	}
	outbox.keptComments[target] = body
	options := []string{postCommentOption}
	if addToReview != nil {
		options = append(options, addToReviewOption)
	}
	options = append(options, offered...)
	return outbox.selection.Run(plugin.Effect{Choice: &plugin.Choice{
		Question: "Where should this comment go?",
		Options:  options,
		Pick: func(option string) plugin.Effect {
			switch option {
			case postCommentOption:
				return plugin.Effect{Then: outbox.postComment(target, body)}
			case addToReviewOption:
				delete(outbox.keptComments, target)
				return plugin.Effect{Notice: addToReview(target, body)}
			}
			outbox.awaitingOffer = &awaitedOffer{target: target, option: option}
			comment := Comment{PullRequest: outbox.pullRequest, Target: target, Body: body}
			return plugin.Effect{Notice: "Handing to " + option + "…", Then: outbox.selection.RunOffer(option, comment)}
		},
		Cancel: func() plugin.Effect {
			return plugin.Effect{Notice: commentKeptMessage}
		},
	}})
}

// awaitedOffer names the comment and the offered action it was handed to.
type awaitedOffer struct {
	target CommentTarget
	option string
}

// finishOffer drops the kept text of a comment handed to another plugin once that plugin's
// command has succeeded, and keeps it for another try when the command failed. It returns the
// command that shows the outcome, or nil when no comment was handed over.
func (outbox *commentOutbox) finishOffer(commandErr error) tea.Cmd {
	offer := outbox.awaitingOffer
	if offer == nil {
		return nil
	}
	outbox.awaitingOffer = nil
	if commandErr != nil {
		return outbox.say("Failed: " + ui.FirstLine(commandErr) + " · press c to try again")
	}
	delete(outbox.keptComments, offer.target)
	return outbox.say("Sent with " + offer.option + ".")
}

func (outbox *commentOutbox) postComment(target CommentTarget, body string) tea.Cmd {
	delete(outbox.keptComments, target)
	notice := "Posting comment…"
	if target.ReplyTo != 0 || target.ReplyAuthor != "" {
		notice = "Posting reply…"
	}
	return tea.Batch(outbox.say(notice), outbox.board.sendComment(outbox.pullRequest, target, body))
}

// finishPost keeps a comment that failed to post for another try and says why in the notice it
// returns. A comment that was posted returns an empty notice.
func (outbox *commentOutbox) finishPost(message commentPostedMessage) (failure string) {
	if message.err != nil {
		outbox.keptComments[message.target] = message.body
		return "Failed: " + ui.FirstLine(message.err) + " · press c to try again"
	}
	delete(outbox.keptComments, message.target)
	return ""
}
