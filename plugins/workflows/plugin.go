// Package workflows shows CI/CD workflow runs across a configured set of repositories, one
// board for each configured section. It is a plugin for the host in internal/plugin, and it has
// no service-specific code: runs come from a Provider.
package workflows

import (
	"flag"

	"github.com/ghmeier/pr-tui/internal/plugin"
)

const pluginName = "workflows"

// tabTitle is the one tab that every section is a pane of.
const tabTitle = "Workflows"

func init() {
	plugin.Register(&workflowsPlugin{})
}

type workflowsPlugin struct{}

func (*workflowsPlugin) Name() string { return pluginName }

func (*workflowsPlugin) Description() string {
	return "boards of CI workflow runs, workflows, and the merge queue; needs [workflows] repositories."
}

var adviceSources plugin.AdviceSources

// RegisterAdvice adds a function that looks at the machine and suggests turning this plugin on.
// Providers call it from init, because only a provider knows which tools make the plugin usable.
func RegisterAdvice(advice func() []plugin.Finding) {
	adviceSources.Register(advice)
}

// Advice is what the registered providers suggest while the plugin is off.
func (*workflowsPlugin) Advice() []plugin.Finding { return adviceSources.Advice() }

// Flags has nothing to register, because this plugin takes no command-line flags.
func (*workflowsPlugin) Flags(*flag.FlagSet) {}

func (*workflowsPlugin) Setup(host *plugin.Host) error {
	settings, err := loadSettings(host.Section)
	if err != nil {
		return err
	}
	provider, err := newProvider(settings.providerName, settings.allRepositories())
	if err != nil {
		return err
	}
	host.AddChecksOf(provider)
	host.AddTool(listWorkflowsTool(provider, settings))
	host.AddTool(startWorkflowTool(provider, settings))
	if feed, reported := runFeed(provider, settings.sections); reported {
		host.AddFeed(feed)
	}
	for _, configured := range settings.sections {
		var board plugin.Board
		switch configured.kind {
		case sectionKindRuns:
			board = runsBoard(provider, configured)
		case sectionKindWorkflows:
			board = workflowsBoard(provider, configured)
		case sectionKindMergeQueue:
			board = mergeQueueBoard(provider, configured)
		}
		// Only boards that can tell when they are idle may refresh quickly, because the
		// workflows list has no run in progress to watch.
		if board.Busy != nil {
			board.RefreshInterval = settings.refreshInterval
		}
		host.AddBoard(board)
	}
	return nil
}

// boardName is the name another plugin passes to AddColumn and AddAction to add to a section's
// board. The rows of a runs section are RunRow, those of a workflows section WorkflowRow, and
// those of a merge queue section QueueRow.
func boardName(title string) string {
	return pluginName + ":" + title
}
