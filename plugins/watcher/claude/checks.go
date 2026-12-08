package claude

import (
	"github.com/ghmeier/pr-tui/internal/plugin"
	"github.com/ghmeier/pr-tui/internal/shell"
	"github.com/ghmeier/pr-tui/plugins/watcher"
)

func init() {
	watcher.RegisterAdvice(suggestWatcher)
}

// Checks is claude on the PATH, which runs every turn. The watcher gives each turn its own tools
// configuration, so Claude Code's own list of servers does not matter to it.
func (*provider) Checks() []plugin.Check {
	return []plugin.Check{{Title: "claude", Run: func() []plugin.Finding {
		return []plugin.Finding{plugin.ProgramFinding("claude", plugin.Finding{
			Severity: plugin.Problem,
			Text:     "claude is not on the PATH, so the watcher cannot wake an agent.",
			Fix:      "Install Claude Code and make sure the claude command is on the PATH, or remove \"watcher\" from plugins.",
		})}
	}}}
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
