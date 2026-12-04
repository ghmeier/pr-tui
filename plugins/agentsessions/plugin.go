// Package agentsessions shows which live agent session is working on each row of another
// plugin's board, and sends a message to that session. It has no session-specific code:
// sessions come from a Provider.
package agentsessions

import (
	"flag"
	"time"

	"github.com/ghmeier/pr-tui/internal/plugin"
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

// Flags has nothing to register, because this plugin takes no command-line flags.
func (*agentSessionsPlugin) Flags(*flag.FlagSet) {}

func (sessions *agentSessionsPlugin) Setup(host *plugin.Host) error {
	settings, err := loadSettings(host.Section)
	if err != nil {
		return err
	}
	provider, err := newProvider(settings.providerName, ProviderSettings{RelayModel: settings.relayModel})
	if err != nil {
		return err
	}
	if host.ToolServerURL() != "" {
		provider = replyLineProvider{Provider: provider}
	}
	for _, tool := range tools(host, provider) {
		host.AddTool(tool)
	}
	if host.Enabled(pullrequests.BoardName) {
		host.AddTool(newSessionStarter(provider, settings.windowCommand, sessions.now).tool())
		host.AddColumn(pullrequests.BoardName, pullRequestColumn(provider))
		host.AddAction(pullrequests.BoardName, pullRequestMessageAction(provider))
		host.AddAction(pullrequests.BoardName, commentAction(provider))
	}
	return nil
}
