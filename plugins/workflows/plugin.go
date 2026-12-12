package workflows

import (
	"flag"

	"github.com/ghmeier/pr-tui/internal/plugin"
)

const pluginName = "workflows"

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

func RegisterAdvice(advice func() []plugin.Finding) {
	adviceSources.Register(advice)
}

func (*workflowsPlugin) Advice() []plugin.Finding { return adviceSources.Advice() }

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
		if board.Busy != nil {
			board.RefreshInterval = settings.refreshInterval
		}
		host.AddBoard(board)
	}
	return nil
}

func boardName(title string) string {
	return pluginName + ":" + title
}
