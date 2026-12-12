package agentsessions

import (
	"slices"
	"strings"

	tea "github.com/charmbracelet/bubbletea"

	"github.com/ghmeier/pr-tui/internal/plugin"
)

func messageAction(provider Provider, prefill func(row plugin.Row) string) plugin.Action {
	return plugin.Action{
		Key:     "c",
		Label:   "message session",
		Applies: hasSessions,
		Run: func(selection plugin.Selection) plugin.Effect {
			opening := prefill(selection.Row)
			return withSession(sessionsOf(selection), "Message which session?", func(session Session) plugin.Effect {
				return writeMessage(provider, selection, session, opening)
			})
		},
	}
}

func sessionsOf(selection plugin.Selection) matchedSessions {
	sessions, _ := selection.Data(columnHeader).(matchedSessions)
	return sessions
}

func withSession(sessions matchedSessions, question string, next func(session Session) plugin.Effect) plugin.Effect {
	if len(sessions) == 1 {
		return next(sessions[0])
	}
	labels := make([]string, len(sessions))
	for index, session := range sessions {
		labels[index] = sessionOption(session)
	}
	return plugin.Effect{Choice: &plugin.Choice{
		Question: question,
		Options:  plugin.UnkeyedOptions(labels),
		Cancel:   func() plugin.Effect { return plugin.Effect{Notice: "Nothing sent"} },
		Pick: func(option string) plugin.Effect {
			if index := slices.Index(labels, option); index >= 0 {
				return next(sessions[index])
			}
			return plugin.Effect{}
		},
	}}
}

func sendMessage(provider Provider, session Session, text string) plugin.Effect {
	return plugin.Effect{
		Notice:  "Sending to " + session.Name + "…",
		Command: func() error { return provider.Send(session, text) },
	}
}

func sessionOption(session Session) string {
	if label := statusLabel(session); label != "" {
		return session.Name + " " + label
	}
	return session.Name
}

func writeMessage(provider Provider, selection plugin.Selection, session Session, opening string) plugin.Effect {
	return plugin.Effect{Edit: &plugin.Edit{
		Text: opening,
		Done: func(text string) tea.Cmd {
			if text == "" || text == strings.TrimSpace(opening) {
				return selection.Run(plugin.Effect{Notice: "Nothing sent"})
			}
			return selection.Run(sendMessage(provider, session, text))
		},
	}}
}
