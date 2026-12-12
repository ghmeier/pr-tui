// Package github is the workflow provider for GitHub Actions. It is the only place in the
// workflows plugin that runs gh or knows the shape of GitHub's responses.
package github

import (
	"path"
	"strings"
	"sync"
	"time"

	"github.com/ghmeier/pr-tui/plugins/workflows"
)

func init() {
	workflows.RegisterProvider("github", func(repositories []workflows.Repository) (workflows.Provider, error) {
		return newProvider(repositories), nil
	})
}

type provider struct {
	// repositories are the ones the plugin shows runs of, which prs --setup reads.
	repositories []workflows.Repository
	// workflowsByRepository keeps each repository's workflows for workflowsLifetime, because
	// their files rarely change and listing them takes two requests. Loads of several
	// repositories run at the same time, so the map is guarded.
	mutex                 sync.Mutex
	workflowsByRepository map[workflows.Repository]*cachedWorkflows
	// runListings keep each repository's shared listing of recent runs.
	runListings map[workflows.Repository]*repositoryRuns
	// keptListings keep the last answer to each runs listing with its entity tag, by endpoint.
	keptListings map[string]keptListing
	// now tells the time that an entry's age is measured against.
	now func() time.Time
}

// workflowsLifetime is how long a repository's workflows are kept, so that a workflow that is
// added, removed, or changed shows up without restarting the program.
const workflowsLifetime = 15 * time.Minute

// cachedWorkflows is what was listed for a repository, and when. Its mutex is held while the
// repository is listed.
type cachedWorkflows struct {
	mutex     sync.Mutex
	workflows []workflows.Workflow
	listedAt  time.Time
	listed    bool
}

func newProvider(repositories []workflows.Repository) *provider {
	return &provider{
		repositories:          repositories,
		workflowsByRepository: map[workflows.Repository]*cachedWorkflows{},
		runListings:           map[workflows.Repository]*repositoryRuns{},
		keptListings:          map[string]keptListing{},
		now:                   time.Now,
	}
}

// baseName is the last element of a workflow's path. A run of a pull request names the
// version of the file it ran with after an @, which is not part of the name.
func baseName(workflowPath string) string {
	file, _, _ := strings.Cut(workflowPath, "@")
	return path.Base(file)
}
