// Package agentplans lists the apl documents (plans, research notes, and handoffs) of local
// checkouts on a board, with the pull requests each one mentions. It runs the apl program in
// each checkout and reads the documents from the checkout's .apl directory.
package agentplans

import (
	"flag"

	"github.com/ghmeier/pr-tui/internal/plugin"
	"github.com/ghmeier/pr-tui/plugins/pullrequests"
)

const pluginName = "agent_plans"

// BoardName is the name of the board, for plugins that add to it.
const BoardName = pluginName

func init() {
	plugin.Register(&agentPlansPlugin{})
}

type agentPlansPlugin struct{}

func (*agentPlansPlugin) Name() string { return pluginName }

func (*agentPlansPlugin) Description() string {
	return "a board of the apl plans, research notes, and handoffs in local checkouts; needs [agent_plans] repositories and the apl program."
}

// Flags has nothing to register, because this plugin takes no command-line flags.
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
	for _, check := range checkoutChecks(settings) {
		host.AddCheck(check)
	}
	host.AddBoard(board(settings))
	host.AddTool(readDocumentTool())
	if host.Enabled(pullrequests.BoardName) {
		host.AddColumn(pullrequests.BoardName, settings.pullRequestColumn())
	}
	return nil
}
