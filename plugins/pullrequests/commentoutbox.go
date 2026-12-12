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
	// keptComments holds each comment that was written but neither sent nor added to the review,
	// such as one that failed to post or whose choice was cancelled, so that the next comment on
	// the same target starts from it, and is sent against the commit it was written on.
	keptComments map[CommentTarget]keptComment
	// handedOff holds, for each comment that was handed to another plugin's action and has not
	// yet had its command finish, the label of that action. The text stays in keptComments until
	// then, so that a send that fails or a choice that is cancelled does not lose it. Several
	// comments can be on their way at once, because the editor runs beside prs.
	handedOff map[CommentTarget]string
}

// keptComment is the text of a comment that was not sent, with the head commit of the diff it was
// written against.
type keptComment struct {
	body   string
	commit string
}

func newCommentOutbox(board *pullRequestBoard, selection plugin.Selection) commentOutbox {
	return commentOutbox{
		board: board, pullRequest: pullRequestOf(selection), selection: selection, keptComments: map[CommentTarget]keptComment{},
		handedOff: map[CommentTarget]string{},
	}
}

// say shows a notice on the screen's board.
func (outbox *commentOutbox) say(notice string) tea.Cmd {
	return outbox.selection.Run(plugin.Effect{Notice: notice})
}

func (outbox *commentOutbox) editComment(text string, done func(text string) tea.Cmd) tea.Cmd {
	return outbox.selection.Run(plugin.Effect{Edit: &plugin.Edit{Text: text, Done: done}})
}

// commitFor is the head commit that a comment on the target is written against: the one it was
// kept with when there is a kept comment, and otherwise the one of the diff on screen now. It is
// read when the person starts writing, because the diff on screen can be replaced while the
// editor is open.
func (outbox *commentOutbox) commitFor(target CommentTarget) string {
	if kept, found := outbox.keptComments[target]; found && kept.commit != "" {
		return kept.commit
	}
	return outbox.pullRequest.HeadCommit
}

// pullRequestAt is the screen's pull request with the head commit that a comment was written
// against.
func (outbox *commentOutbox) pullRequestAt(commit string) PullRequest {
	pr := outbox.pullRequest
	if commit != "" {
		pr.HeadCommit = commit
	}
	return pr
}

// askWhere asks what to do with a comment that was just written against the diff of the given
// head commit, and keeps its text until it is sent or added to the review, so that cancelling
// does not lose it. A comment that cannot join a
// review, because addToReview is nil, is posted at once when no other plugin offers a place for
// it, because posting is then the only choice. addToReview saves the comment with its commit and returns
// the notice to show.
func (outbox *commentOutbox) askWhere(target CommentTarget, body string, commit string, addToReview func(CommentTarget, string, string) string) tea.Cmd {
	offered := outbox.selection.Offers(CommentKind)
	if addToReview == nil && len(offered) == 0 {
		return outbox.postComment(target, commit, body)
	}
	outbox.keptComments[target] = keptComment{body: body, commit: commit}
	options := []plugin.ChoiceOption{{Key: "p", Label: postCommentOption}}
	if addToReview != nil {
		options = append(options, plugin.ChoiceOption{Key: "r", Label: addToReviewOption})
	}
	options = append(options, offered...)
	return outbox.selection.Run(plugin.Effect{Choice: &plugin.Choice{
		Question: "Where should this comment go?",
		Options:  options,
		Pick: func(option string) plugin.Effect {
			switch option {
			case postCommentOption:
				return plugin.Effect{Then: outbox.postComment(target, commit, body)}
			case addToReviewOption:
				delete(outbox.keptComments, target)
				return plugin.Effect{Notice: addToReview(target, commit, body)}
			}
			outbox.handedOff[target] = option
			comment := Comment{PullRequest: outbox.pullRequestAt(commit), Target: target, Body: body}
			return plugin.Effect{Notice: "Handing to " + option + "…", Then: outbox.selection.RunOffer(option, comment)}
		},
		Cancel: func() plugin.Effect {
			return plugin.Effect{Notice: commentKeptMessage}
		},
	}})
}

// finishOffer drops the kept text of a comment handed to another plugin once that plugin's
// command has succeeded, and keeps it for another try when the command failed. It returns the
// command that shows the outcome, or nil when the finished command was not for a comment handed
// over from this screen's pull request.
func (outbox *commentOutbox) finishOffer(message plugin.CommandFinished) tea.Cmd {
	comment, isComment := message.Offered.(Comment)
	if !isComment || comment.PullRequest.URL != outbox.pullRequest.URL {
		return nil
	}
	option, handedOff := outbox.handedOff[comment.Target]
	if !handedOff {
		return nil
	}
	delete(outbox.handedOff, comment.Target)
	if message.Err != nil {
		return outbox.say("Failed: " + ui.FirstLine(message.Err) + " · press c to try again")
	}
	delete(outbox.keptComments, comment.Target)
	return outbox.say("Sent with " + option + ".")
}

func (outbox *commentOutbox) postComment(target CommentTarget, commit, body string) tea.Cmd {
	delete(outbox.keptComments, target)
	notice := "Posting comment…"
	if target.ReplyTo != 0 || target.ReplyAuthor != "" {
		notice = "Posting reply…"
	}
	return tea.Batch(outbox.say(notice), outbox.board.sendComment(outbox.selection, outbox.pullRequestAt(commit), target, body))
}

// finishPost keeps a comment that failed to post for another try and says why in the notice it
// returns. A comment that was posted returns an empty notice.
func (outbox *commentOutbox) finishPost(message commentPostedMessage) (failure string) {
	if message.err != nil {
		outbox.keptComments[message.target] = keptComment{body: message.body, commit: message.commit}
		return "Failed: " + ui.FirstLine(message.err) + " · press c to try again"
	}
	delete(outbox.keptComments, message.target)
	return ""
}
