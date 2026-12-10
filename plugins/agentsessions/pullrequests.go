package agentsessions

import (
	"github.com/ghmeier/pr-tui/internal/plugin"
	"github.com/ghmeier/pr-tui/plugins/pullrequests"
)

// worksOnPullRequest is true when the session has mentioned the pull request, or is on its head
// branch in a checkout of the same repository. The repository is compared by name, because that
// is all a session knows of its checkout.
func worksOnPullRequest(session Session, pullRequest pullrequests.PullRequest) bool {
	repository := pullRequest.Repository
	for _, mentioned := range session.PullRequests {
		if mentioned.Repository == repository.Owner+"/"+repository.Name && mentioned.Number == pullRequest.Number {
			return true
		}
	}
	return session.Branch != "" && session.Branch == pullRequest.HeadBranch && session.Repository == repository.Name
}

func pullRequestColumn(provider Provider) plugin.Column {
	return sessionColumn(provider, pullrequests.StateColumn, func(rows []plugin.Row) map[string]matcher {
		matchers := map[string]matcher{}
		for _, row := range rows {
			if pullRequestRow, isPullRequest := row.(pullrequests.Row); isPullRequest {
				pullRequest := pullRequestRow.PullRequest
				matchers[row.Key()] = func(session Session) bool { return worksOnPullRequest(session, pullRequest) }
			}
		}
		return matchers
	})
}

func pullRequestMessageAction(provider Provider) plugin.Action {
	return messageAction(provider, func(row plugin.Row) string {
		return row.(pullrequests.Row).PullRequest.MessagePrefill()
	})
}

// commentAction sends a comment written on the diff screen to a session that works on the pull
// request. The text is already written, so no editor opens.
func commentAction(provider Provider) plugin.Action {
	return plugin.Action{
		Key:     "s",
		Takes:   pullrequests.CommentKind,
		Label:   "send to agent session",
		Applies: hasSessions,
		Run: func(selection plugin.Selection) plugin.Effect {
			comment, isComment := selection.Value.(pullrequests.Comment)
			if !isComment {
				return plugin.Effect{Notice: "Nothing sent: this is not a comment"}
			}
			text := comment.Message()
			return withSession(sessionsOf(selection), "Send to which session?", func(session Session) plugin.Effect {
				return sendMessage(provider, session, text)
			})
		},
	}
}

func hasSessions(selection plugin.Selection) bool {
	return len(sessionsOf(selection)) > 0
}
