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
	repositories          []workflows.Repository
	mutex                 sync.Mutex
	workflowsByRepository map[workflows.Repository]*cachedWorkflows
	runListings           map[workflows.Repository]*repositoryRuns
	keptListings          map[string]keptListing
	now                   func() time.Time
}

const workflowsLifetime = 15 * time.Minute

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

// A run of a pull request names the version of the file it ran with after an @.
func baseName(workflowPath string) string {
	file, _, _ := strings.Cut(workflowPath, "@")
	return path.Base(file)
}
