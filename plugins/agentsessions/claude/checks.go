package claude

import (
	"github.com/ghmeier/pr-tui/internal/plugin"
	"github.com/ghmeier/pr-tui/internal/shell"
	"github.com/ghmeier/pr-tui/plugins/agentsessions"
)

func init() {
	agentsessions.RegisterAdvice(suggestAgentSessions)
}

// Checks is claude on the PATH, which lists sessions and delivers messages.
func (provider) Checks() []plugin.Check {
	return []plugin.Check{{Title: "claude", Run: func() []plugin.Finding {
		if _, err := shell.LookPath("claude"); err != nil {
			return []plugin.Finding{{
				Severity: plugin.Problem,
				Text:     "claude is not on the PATH, so agent_sessions cannot list sessions or send messages.",
				Fix:      "Install Claude Code and make sure the claude command is on the PATH, or remove \"agent_sessions\" from plugins.",
			}}
		}
		return []plugin.Finding{{Severity: plugin.Passed, Text: "claude is on the PATH."}}
	}}}
}

// suggestAgentSessions offers the plugin to anyone who has claude.
func suggestAgentSessions() []plugin.Finding {
	if _, err := shell.LookPath("claude"); err != nil {
		return nil
	}
	return []plugin.Finding{{
		Severity: plugin.Suggestion,
		Text:     "claude is on the PATH, so the agent_sessions plugin could show the Claude Code session working on each pull request and message it.",
		Fix:      "Add \"agent_sessions\" to plugins.",
	}}
}
