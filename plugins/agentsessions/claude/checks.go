package claude

import (
	"fmt"
	"strings"

	"github.com/ghmeier/pr-tui/internal/plugin"
	"github.com/ghmeier/pr-tui/internal/shell"
	"github.com/ghmeier/pr-tui/plugins/agentsessions"
)

func init() {
	agentsessions.RegisterAdvice(suggestAgentSessions)
}

func (provider provider) Checks() []plugin.Check {
	checks := []plugin.Check{{Title: "claude", Run: func() []plugin.Finding {
		return []plugin.Finding{plugin.ProgramFinding("claude", plugin.Finding{
			Severity: plugin.Problem,
			Text:     "claude is not on the PATH, so agent_sessions cannot list sessions or send messages.",
			Fix:      "Install Claude Code and make sure the claude command is on the PATH, or remove \"agent_sessions\" from plugins.",
		})}
	}}}
	if provider.toolServerURL != "" {
		checks = append(checks, plugin.Check{Title: "claude mcp prs", Run: provider.checkRegistration})
	}
	return checks
}

func (provider provider) checkRegistration() []plugin.Finding {
	if _, err := shell.LookPath("claude"); err != nil {
		return nil
	}
	url := provider.toolServerURL
	add := "claude mcp add --transport http --scope user prs " + url
	output, err := shell.Run("claude", "mcp", "get", "prs")
	switch {
	case err != nil:
		return []plugin.Finding{{
			Severity: plugin.Warning,
			Text:     "Claude Code has no MCP server named prs, so your own Claude sessions cannot read the boards.",
			Fix:      "Run: " + add,
		}}
	// The output layout is Claude Code's to change, so the address is searched for, not parsed.
	case !strings.Contains(string(output), url):
		return []plugin.Finding{{
			Severity: plugin.Warning,
			Text:     fmt.Sprintf("Claude Code's MCP server named prs is not at %s, so your own Claude sessions cannot read the boards.", url),
			Fix:      "Run: claude mcp remove prs --scope user, then: " + add,
		}}
	}
	return []plugin.Finding{{Severity: plugin.Passed, Text: "Claude Code has an MCP server named prs at " + url + "."}}
}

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
