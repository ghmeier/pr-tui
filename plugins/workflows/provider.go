package workflows

import (
	"github.com/ghmeier/pr-tui/internal/plugin"
	"github.com/ghmeier/pr-tui/internal/registry"
)

// Provider is where workflow runs come from. Every method that takes a repository, a workflow
// or a run is given the values the provider itself returned, and may block on the network.
type Provider interface {
	// Runs returns the repository's most recent runs that match the query, newest first.
	Runs(query RunQuery) ([]Run, error)
	// Workflows lists the repository's workflows with their triggers and schedules.
	Workflows(repository Repository) ([]Workflow, error)
	// LatestRuns returns the most recent run of each workflow among the repository's recent
	// runs, keyed by the workflow's file base name. Workflows without a recent run are absent.
	LatestRuns(repository Repository) (map[string]Run, error)
	// LatestRun returns the workflow's most recent run, and false when it has never run.
	LatestRun(workflow Workflow) (Run, bool, error)
	Jobs(run Run) ([]Job, error)
	// MergeQueue lists the pull requests in the repository's merge queue, front first. A
	// repository without a merge queue has an empty one.
	MergeQueue(repository Repository) ([]QueueEntry, error)
	// StartWorkflow starts a manual run of the workflow on the branch with the given input
	// values, keyed by input name.
	StartWorkflow(workflow Workflow, branch string, inputs map[string]string) error
	// Rerun runs a finished run again, only its failed jobs when failedOnly is set.
	Rerun(run Run, failedOnly bool) error
}

// RepositoryChecker is a provider that can test whether it reads the repositories the plugin is set
// up with, for prs --setup. The provider is made before the settings are read, so it is given them
// here.
type RepositoryChecker interface {
	RepositoryChecks(repositories []Repository) []plugin.Check
}

// ProviderFactory makes a provider. A provider reads nothing from the configuration file: the
// repositories are the plugin's setting, and the login of the tool it calls is its credential.
type ProviderFactory func() (Provider, error)

var providers = registry.New[ProviderFactory](pluginName, "workflow provider")

// RegisterProvider makes a provider selectable by the name used in the configuration file.
// Providers call it from init, so a program gets the providers it imports.
func RegisterProvider(name string, factory ProviderFactory) {
	providers.Register(name, factory)
}

func newProvider(name string) (Provider, error) {
	factory, err := providers.Lookup(name)
	if err != nil {
		return nil, err
	}
	return factory()
}
