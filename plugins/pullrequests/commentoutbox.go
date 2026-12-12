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

type commentOutbox struct {
	board        *pullRequestBoard
	pullRequest  PullRequest
	selection    plugin.Selection
	keptComments map[CommentTarget]keptComment
	handedOff    map[CommentTarget]string
}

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

func (outbox *commentOutbox) say(notice string) tea.Cmd {
	return outbox.selection.Run(plugin.Effect{Notice: notice})
}

func (outbox *commentOutbox) editComment(text string, done func(text string) tea.Cmd) tea.Cmd {
	return outbox.selection.Run(plugin.Effect{Edit: &plugin.Edit{Text: text, Done: done}})
}

func (outbox *commentOutbox) commitFor(target CommentTarget) string {
	if kept, found := outbox.keptComments[target]; found && kept.commit != "" {
		return kept.commit
	}
	return outbox.pullRequest.HeadCommit
}

func (outbox *commentOutbox) pullRequestAt(commit string) PullRequest {
	pr := outbox.pullRequest
	if commit != "" {
		pr.HeadCommit = commit
	}
	return pr
}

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

func (outbox *commentOutbox) finishPost(message commentPostedMessage) (failed bool) {
	if message.err != nil {
		outbox.keptComments[message.target] = keptComment{body: message.body, commit: message.commit}
		return true
	}
	delete(outbox.keptComments, message.target)
	return false
}
