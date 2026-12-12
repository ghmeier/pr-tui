package claude

import (
	"github.com/ghmeier/pr-tui/internal/plugin"
	"github.com/ghmeier/pr-tui/internal/shell"
	"github.com/ghmeier/pr-tui/plugins/watcher"
)

func init() {
	watcher.RegisterAdvice(suggestWatcher)
}

func (*provider) Checks() []plugin.Check {
	return []plugin.Check{{Title: "claude", Run: func() []plugin.Finding {
		return []plugin.Finding{plugin.ProgramFinding("claude", plugin.Finding{
			Severity: plugin.Problem,
			Text:     "claude is not on the PATH, so the watcher cannot wake an agent.",
			Fix:      "Install Claude Code and make sure the claude command is on the PATH, or remove \"watcher\" from plugins.",
		})}
	}}}
}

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
