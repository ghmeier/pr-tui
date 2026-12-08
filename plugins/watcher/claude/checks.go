package claude

import (
	"fmt"
	"strings"

	"github.com/ghmeier/pr-tui/internal/plugin"
	"github.com/ghmeier/pr-tui/internal/shell"
	"github.com/ghmeier/pr-tui/plugins/watcher"
)

func init() {
	watcher.RegisterAdvice(suggestWatcher)
}

// Checks is claude on the PATH, and prs known to Claude Code at the address it serves its tools on.
func (provider *provider) Checks() []plugin.Check {
	return []plugin.Check{{Title: "claude", Run: provider.checkClaude}}
}

func (provider *provider) checkClaude() []plugin.Finding {
	if _, err := shell.LookPath("claude"); err != nil {
		return []plugin.Finding{{
			Severity: plugin.Problem,
			Text:     "claude is not on the PATH, so the watcher cannot wake an agent.",
			Fix:      "Install Claude Code and make sure the claude command is on the PATH, or remove \"watcher\" from plugins.",
		}}
	}
	return []plugin.Finding{{Severity: plugin.Passed, Text: "claude is on the PATH."}, provider.checkRegistration()}
}

// checkRegistration says whether Claude Code knows a server named prs at the tools address. The
// watcher passes the address to its own turns, so this is for the person's own Claude sessions,
// which read the boards through the same entry. The output is searched for the address instead of
// parsed, because its layout is Claude Code's to change.
func (provider *provider) checkRegistration() plugin.Finding {
	url := provider.settings.ToolServerURL
	add := "claude mcp add --transport http --scope user prs " + url
	output, err := shell.Run("claude", "mcp", "get", "prs")
	switch {
	case err != nil:
		return plugin.Finding{
			Severity: plugin.Warning,
			Text:     "Claude Code has no MCP server named prs, so your own Claude sessions cannot read the boards.",
			Fix:      "Run: " + add,
		}
	case !strings.Contains(string(output), url):
		return plugin.Finding{
			Severity: plugin.Warning,
			Text:     fmt.Sprintf("Claude Code's MCP server named prs is not at %s, so your own Claude sessions cannot read the boards.", url),
			Fix:      "Run: claude mcp remove prs --scope user, then: " + add,
		}
	}
	return plugin.Finding{Severity: plugin.Passed, Text: "Claude Code has an MCP server named prs at " + url + "."}
}

// suggestWatcher offers the plugin to anyone who has claude.
func suggestWatcher() []plugin.Finding {
	if _, err := shell.LookPath("claude"); err != nil {
		return nil
	}
	return []plugin.Finding{{
		Severity: plugin.Suggestion,
		Text:     "claude is on the PATH, so the watcher plugin could wake an agent on board events.",
		Fix:      "Add \"watcher\" to plugins. It needs [mcp] address to be set.",
	}}
}
