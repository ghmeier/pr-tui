package watcher

import (
	"strings"

	tea "github.com/charmbracelet/bubbletea"

	"github.com/ghmeier/pr-tui/internal/plugin"
	"github.com/ghmeier/pr-tui/plugins/pullrequests"
)

func messageAction(loop *turnLoop, prefill func(row plugin.Row) string) plugin.Action {
	return plugin.Action{
		Key:   "C",
		Label: "message watcher",
		Run: func(selection plugin.Selection) plugin.Effect {
			opening := prefill(selection.Row)
			return plugin.Effect{Edit: &plugin.Edit{
				Text: opening,
				Done: func(text string) tea.Cmd {
					if text == "" || text == strings.TrimSpace(opening) {
						return selection.Run(plugin.Effect{Notice: "Nothing sent"})
					}
					loop.sendMessage(text)
					return selection.Run(plugin.Effect{Notice: sentNotice(loop), Then: wakeChat})
				},
			}}
		},
	}
}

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
				After:  wakeChat,
				Command: func() error {
					loop.sendMessage(text)
					return nil
				},
			}
		},
	}
}

func sentNotice(loop *turnLoop) string {
	if loop.isPaused() {
		return "The watcher is paused; it reads this when it resumes"
	}
	return "Sent to the watcher"
}
