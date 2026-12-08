// Package agentsessions shows which live agent session is working on each row of another
// plugin's board, and sends a message to that session. It has no session-specific code:
// sessions come from a Provider.
package agentsessions

import (
	"flag"
	"fmt"
	"time"

	"github.com/ghmeier/pr-tui/internal/plugin"
	"github.com/ghmeier/pr-tui/internal/shell"
	"github.com/ghmeier/pr-tui/plugins/pullrequests"
)

const pluginName = "agent_sessions"

func init() {
	plugin.Register(&agentSessionsPlugin{now: time.Now})
}

type agentSessionsPlugin struct {
	// now tells the time for the rule that spaces out session starts.
	now func() time.Time
}

func (*agentSessionsPlugin) Name() string { return pluginName }

func (*agentSessionsPlugin) Description() string {
	return "shows the agent session working on each pull request and sends it messages; needs the session provider's program on the PATH."
}

var adviceSources plugin.AdviceSources

// RegisterAdvice adds a function that looks at the machine and suggests turning this plugin on.
// Providers call it from init, because only a provider knows which tools make the plugin usable.
func RegisterAdvice(advice func() []plugin.Finding) {
	adviceSources.Register(advice)
}

// Advice is what the registered providers suggest while the plugin is off.
func (*agentSessionsPlugin) Advice() []plugin.Finding { return adviceSources.Advice() }

// windowCommandCheck says whether the program that opens a window for start_session is installed.
func windowCommandCheck(windowCommand []string) plugin.Check {
	return plugin.Check{Title: "[agent_sessions] window_command", Run: func() []plugin.Finding {
		if _, err := shell.LookPath(windowCommand[0]); err != nil {
			return []plugin.Finding{{
				Severity: plugin.Warning,
				Text:     fmt.Sprintf("[agent_sessions] window_command runs %q, which is not on the PATH, so start_session cannot open a window.", windowCommand[0]),
				Fix:      fmt.Sprintf("Install %s, or set [agent_sessions] window_command to a program that is installed, or remove the key to turn start_session off.", windowCommand[0]),
			}}
		}
		return []plugin.Finding{{Severity: plugin.Passed, Text: fmt.Sprintf("[agent_sessions] window_command runs %q, which is on the PATH.", windowCommand[0])}}
	}}
}

// Flags has nothing to register, because this plugin takes no command-line flags.
func (*agentSessionsPlugin) Flags(*flag.FlagSet) {}

func (sessions *agentSessionsPlugin) Setup(host *plugin.Host) error {
	settings, err := loadSettings(host.Section)
	if err != nil {
		return err
	}
	provider, err := newProvider(settings.providerName, ProviderSettings{RelayModel: settings.relayModel, ToolServerURL: host.ToolServerURL()})
	if err != nil {
		return err
	}
	host.AddChecksOf(provider)
	if host.ToolServerURL() != "" {
		provider = replyLineProvider{Provider: provider}
	}
	for _, tool := range tools(host, provider) {
		host.AddTool(tool)
	}
	if host.Enabled(pullrequests.BoardName) {
		if len(settings.windowCommand) > 0 {
			host.AddCheck(windowCommandCheck(settings.windowCommand))
		}
		host.AddTool(newSessionStarter(provider, settings.windowCommand, sessions.now).tool())
		host.AddColumn(pullrequests.BoardName, pullRequestColumn(provider))
		host.AddAction(pullrequests.BoardName, pullRequestMessageAction(provider))
		host.AddAction(pullrequests.BoardName, commentAction(provider))
	}
	return nil
}
