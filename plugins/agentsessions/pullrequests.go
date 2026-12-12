package agentsessions

import (
	"github.com/ghmeier/pr-tui/internal/plugin"
	"github.com/ghmeier/pr-tui/plugins/pullrequests"
)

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
	return sessionColumn(provider, pullrequests.StateColumn, matchRows(func(session Session, row pullrequests.Row) bool {
		return worksOnPullRequest(session, row.PullRequest)
	}))
}

func pullRequestMessageAction(provider Provider) plugin.Action {
	return messageAction(provider, func(row plugin.Row) string {
		return row.(pullrequests.Row).PullRequest.MessagePrefill()
	})
}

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
