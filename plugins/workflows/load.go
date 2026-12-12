package workflows

import (
	"slices"
	"sync"

	"github.com/ghmeier/pr-tui/internal/plugin"
)

type slots chan struct{}

func newSlots(size int) slots { return make(slots, size) }

func (limit slots) hold() (release func()) {
	limit <- struct{}{}
	return func() { <-limit }
}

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

func inEach[Item, Result any](items []Item, lookup func(Item) ([]Result, error)) ([]Result, error) {
	results, failures := inEachWithFailures(items, lookup)
	for _, failure := range failures {
		if failure != nil {
			return nil, failure
		}
	}
	return slices.Concat(results...), nil
}

func rowsOf[Item any](items []Item, wrap func(Item) plugin.Row) []plugin.Row {
	rows := make([]plugin.Row, len(items))
	for index, item := range items {
		rows[index] = wrap(item)
	}
	return rows
}

func matchesWorkflow(wanted []string, name, file string) bool {
	return len(wanted) == 0 || slices.Contains(wanted, name) || slices.Contains(wanted, file)
}

func (settings boardSettings) agentsMayStart(workflow Workflow) bool {
	return len(settings.agentWorkflows) > 0 && matchesWorkflow(settings.agentWorkflows, workflow.Name, workflow.File)
}

func (configured section) matchesRun(run Run) bool {
	return matchesWorkflow(configured.workflows, run.Workflow, run.WorkflowFile) &&
		(len(configured.statuses) == 0 || slices.Contains(configured.statuses, run.Status)) &&
		(len(configured.triggers) == 0 || slices.Contains(configured.triggers, run.Trigger))
}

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
