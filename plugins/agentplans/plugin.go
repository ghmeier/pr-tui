package agentplans

import (
	"flag"

	"github.com/ghmeier/pr-tui/internal/plugin"
	"github.com/ghmeier/pr-tui/plugins/pullrequests"
)

const pluginName = "agent_plans"

const BoardName = pluginName

func init() {
	plugin.Register(&agentPlansPlugin{})
}

type agentPlansPlugin struct{}

func (*agentPlansPlugin) Name() string { return pluginName }

func (*agentPlansPlugin) Description() string {
	return "a board of the apl plans, research notes, and handoffs in local checkouts; needs [agent_plans] repositories and the apl program."
}

func (*agentPlansPlugin) Flags(*flag.FlagSet) {}

func (*agentPlansPlugin) Setup(host *plugin.Host) error {
	settings, err := loadSettings(host.Section, host.ResolvePath)
	if err != nil {
		return err
	}
	provider, err := newProvider(settings.providerName)
	if err != nil {
		return err
	}
	settings.logins = newLoginResolver(provider)
	settings.editor = host.Editor()
	for _, check := range aplChecks() {
		host.AddCheck(check)
	}
	host.AddBoard(board(settings))
	host.AddTool(readDocumentTool())
	if host.Enabled(pullrequests.BoardName) {
		host.AddColumn(pullrequests.BoardName, settings.pullRequestColumn())
	}
	return nil
}
