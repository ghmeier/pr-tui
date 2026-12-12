package workflows

import (
	"slices"
	"sync"

	"github.com/ghmeier/pr-tui/internal/plugin"
)

// slots bounds how many requests are in flight at once across callers that share it.
type slots chan struct{}

func newSlots(size int) slots { return make(slots, size) }

// hold waits for a free slot and returns the function that frees it.
func (limit slots) hold() (release func()) {
	limit <- struct{}{}
	return func() { <-limit }
}

// inEachWithFailures runs the lookup for every item at the same time, so that a slow one does
// not hold up the others. The results and the failures are both in the order of the items.
func inEachWithFailures[Item, Result any](items []Item, lookup func(Item) ([]Result, error)) ([][]Result, []error) {
	results := make([][]Result, len(items))
	failures := make([]error, len(items))
	var group sync.WaitGroup
	for index, item := range items {
		group.Go(func() {
			results[index], failures[index] = lookup(item)
		})
	}
	group.Wait()
	return results, failures
}

// inEach looks up every item at the same time and joins the results in the order of the items.
// The first failure, in that order, is the one returned.
func inEach[Item, Result any](items []Item, lookup func(Item) ([]Result, error)) ([]Result, error) {
	results, failures := inEachWithFailures(items, lookup)
	for _, failure := range failures {
		if failure != nil {
			return nil, failure
		}
	}
	return slices.Concat(results...), nil
}

// rowsOf wraps each item as a row of a board.
func rowsOf[Item any](items []Item, wrap func(Item) plugin.Row) []plugin.Row {
	rows := make([]plugin.Row, len(items))
	for index, item := range items {
		rows[index] = wrap(item)
	}
	return rows
}

// matchesWorkflow says whether a workflow, given by its name and its file's base name, is
// among the names a section asks for. A section that names none wants every workflow.
func matchesWorkflow(wanted []string, name, file string) bool {
	return len(wanted) == 0 || slices.Contains(wanted, name) || slices.Contains(wanted, file)
}

// agentsMayStart says whether [workflows] agent_workflows names the workflow. Unlike a section,
// an empty list allows none.
func (settings boardSettings) agentsMayStart(workflow Workflow) bool {
	return len(settings.agentWorkflows) > 0 && matchesWorkflow(settings.agentWorkflows, workflow.Name, workflow.File)
}

func (configured section) matchesRun(run Run) bool {
	return matchesWorkflow(configured.workflows, run.Workflow, run.WorkflowFile) &&
		(len(configured.statuses) == 0 || slices.Contains(configured.statuses, run.Status)) &&
		(len(configured.triggers) == 0 || slices.Contains(configured.triggers, run.Trigger))
}

// coversRun says whether the section lists runs like this one, whatever the run's status is and
// however many runs the section keeps, so that it can tell when a run leaves the section's rows.
func (configured section) coversRun(run Run) bool {
	return slices.Contains(configured.repositories, run.Repository) &&
		matchesWorkflow(configured.workflows, run.Workflow, run.WorkflowFile) &&
		(len(configured.triggers) == 0 || slices.Contains(configured.triggers, run.Trigger))
}

func (configured section) matchesWorkflow(workflow Workflow) bool {
	if !matchesWorkflow(configured.workflows, workflow.Name, workflow.File) {
		return false
	}
	if len(configured.triggers) == 0 {
		return true
	}
	return slices.ContainsFunc(workflow.Triggers, func(trigger Trigger) bool {
		return slices.Contains(configured.triggers, trigger)
	})
}
