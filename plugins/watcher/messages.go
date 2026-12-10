package watcher

import (
	"strings"

	tea "github.com/charmbracelet/bubbletea"

	"github.com/ghmeier/pr-tui/internal/plugin"
	"github.com/ghmeier/pr-tui/plugins/pullrequests"
)

// messageAction writes a message about the selected pull request in the editor and queues it for
// the watcher. It applies to every pull request, because the watcher needs no session of its own to
// work on one.
func messageAction(loop *turnLoop) plugin.Action {
	return plugin.Action{
		Key:   "C",
		Label: "message watcher",
		Run: func(selection plugin.Selection) plugin.Effect {
			opening := selection.Row.(pullrequests.Row).PullRequest.MessagePrefill()
			return plugin.Effect{Edit: &plugin.Edit{
				Text: opening,
				Done: func(text string) tea.Cmd {
					if text == "" || text == strings.TrimSpace(opening) {
						return selection.Run(plugin.Effect{Notice: "Nothing sent"})
					}
					loop.sendMessage(text)
					return selection.Run(plugin.Effect{Notice: sentNotice(loop)})
				},
			}}
		},
	}
}

// commentAction queues a comment written on the diff or description screen for the watcher. The
// send happens in the command, so that the screen learns the comment was handed over and drops its
// kept text.
func commentAction(loop *turnLoop) plugin.Action {
	return plugin.Action{
		Key:   "w",
		Takes: pullrequests.CommentKind,
		Label: "send to watcher",
		Run: func(selection plugin.Selection) plugin.Effect {
			comment, isComment := selection.Value.(pullrequests.Comment)
			if !isComment {
				return plugin.Effect{Notice: "Nothing sent: this is not a comment"}
			}
			text := comment.Message()
			return plugin.Effect{
				Notice: sentNotice(loop),
				Command: func() error {
					loop.sendMessage(text)
					return nil
				},
			}
		},
	}
}

// sentNotice says the message was queued, and that the watcher will only read it later when waking
// is paused.
func sentNotice(loop *turnLoop) string {
	if loop.isPaused() {
		return "The watcher is paused; it reads this when it resumes"
	}
	return "Sent to the watcher"
}
