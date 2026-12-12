package workflows

import (
	"slices"
	"strings"
	"sync"
	"time"

	"github.com/ghmeier/pr-tui/internal/plugin"
	"github.com/ghmeier/pr-tui/internal/ui"
)

const lastRunHeader = "Last run"

// WorkflowRow is a workflow as a row of a workflows section. Other plugins that add columns or
// actions to the board receive these.
type WorkflowRow struct {
	Workflow Workflow
}

// Key is the workflow's repository and file, which stay the same across refreshes.
func (row WorkflowRow) Key() string {
	return row.Workflow.Repository.FullName() + "/" + row.Workflow.File
}

// lastRun is what the Last run column loads for a workflow. A workflow that has never run is
// loaded, with Exists false. Its fields are exported so that the column can save it.
type lastRun struct {
	Run    Run
	Exists bool
}

func workflowsBoard(provider Provider, configured section) plugin.Board {
	fallbacks := newLatestRunFallbacks(provider)
	workflowOf := func(row plugin.Row) Workflow { return row.(WorkflowRow).Workflow }
	return plugin.Board{
		Name:    boardName(configured.title),
		Title:   configured.title,
		Tab:     tabTitle,
		RowNoun: "workflows",
		Load:    func() ([]plugin.Row, error) { return loadWorkflows(provider, configured) },
		Restore: plugin.RestoreRows[WorkflowRow],
		Columns: []plugin.Column{
			plugin.TextColumn("Repo", 0, false, func(row plugin.Row) string { return workflowOf(row).Repository.Name }),
			plugin.TextColumn("Workflow", 0, true, func(row plugin.Row) string { return workflowOf(row).Name }),
			plugin.TextColumn("Schedule", 30, false, func(row plugin.Row) string { return strings.Join(workflowOf(row).Schedules, ", ") }),
			{Header: lastRunHeader, Cell: func(_ plugin.Row, data any) []ui.Segment { return lastRunSegments(data) },
				Load:    func(rows []plugin.Row) []plugin.Fetch { return fetchLastRuns(provider, fallbacks, rows) },
				Restore: plugin.RestoreValues[lastRun]},
		},
		Actions: []plugin.Action{
			{Key: "enter", Label: "jobs", Run: func(selection plugin.Selection) plugin.Effect {
				latest, loaded := selection.Data(lastRunHeader).(lastRun)
				switch {
				case !loaded:
					return plugin.Effect{Notice: "The last run is still loading"}
				case !latest.Exists:
					return plugin.Effect{Notice: "No runs yet"}
				}
				return plugin.Effect{Screen: newRunScreen(provider, latest.Run, selection)}
			}},
			{Key: "x", Label: "run", Run: func(selection plugin.Selection) plugin.Effect {
				workflow := workflowOf(selection.Row)
				if !workflow.startableByHand() {
					return plugin.Effect{Notice: workflow.Name + " cannot be started by hand"}
				}
				return plugin.Effect{Screen: newFormScreen(provider, workflow, selection)}
			}},
			{Key: "o", Label: "open", Run: func(selection plugin.Selection) plugin.Effect {
				return openInBrowser(workflowOf(selection.Row).URL)
			}},
		},
		Facets: []plugin.Facet{{
			Title: "Repository", OptionsFromRows: true,
			Value: func(row plugin.Row) string { return workflowOf(row).Repository.FullName() },
		}},
	}
}

func loadWorkflows(provider Provider, configured section) ([]plugin.Row, error) {
	workflows, err := inEach(configured.repositories, provider.Workflows)
	if err != nil {
		return nil, err
	}
	workflows = slices.DeleteFunc(workflows, func(workflow Workflow) bool { return !configured.matchesWorkflow(workflow) })
	return rowsOf(workflows, func(workflow Workflow) plugin.Row { return WorkflowRow{Workflow: workflow} }), nil
}

// fetchLastRuns makes two fetches for each repository, so that a slow repository leaves only its
// own cells loading. The first delivers the workflows that the repository's recent runs answer,
// which is most of them. The second looks up the latest run of each workflow that had none among
// them, which takes longer, so that those lookups do not hold back the first fetch's cells.
func fetchLastRuns(provider Provider, fallbacks *latestRunFallbacks, rows []plugin.Row) []plugin.Fetch {
	var repositories []Repository
	rowsByRepository := map[Repository][]plugin.Row{}
	for _, row := range rows {
		repository := row.(WorkflowRow).Workflow.Repository
		if _, seen := rowsByRepository[repository]; !seen {
			repositories = append(repositories, repository)
		}
		rowsByRepository[repository] = append(rowsByRepository[repository], row)
	}
	var fetches []plugin.Fetch
	for _, repository := range repositories {
		// Both fetches need the recent runs, and the provider is asked once for them.
		recent := sync.OnceValues(func() (map[string]Run, error) { return provider.LatestRuns(repository) })
		repositoryRows := rowsByRepository[repository]
		fetches = append(fetches,
			func() (map[string]any, error) { return lastRunsFromRecentRuns(recent, repositoryRows) },
			func() (map[string]any, error) { return lastRunsFromLookups(recent, fallbacks, repositoryRows) },
		)
	}
	return fetches
}

// lastRunsFromRecentRuns loads the last run of the rows' workflows that the recent runs include.
func lastRunsFromRecentRuns(recent func() (map[string]Run, error), rows []plugin.Row) (map[string]any, error) {
	runs, err := recent()
	if err != nil {
		return nil, err
	}
	values := map[string]any{}
	for _, row := range rows {
		if run, found := runs[row.(WorkflowRow).Workflow.File]; found {
			values[row.Key()] = lastRun{Run: run, Exists: true}
		}
	}
	return values, nil
}

// lastRunsFromLookups loads the last run of the rows' workflows that the recent runs do not
// include. A workflow whose own lookup fails is left out, so that it alone stays unloaded.
func lastRunsFromLookups(recent func() (map[string]Run, error), fallbacks *latestRunFallbacks, rows []plugin.Row) (map[string]any, error) {
	runs, err := recent()
	if err != nil {
		return nil, err
	}
	latest := make([]lastRun, len(rows))
	answered := make([]bool, len(rows))
	var group sync.WaitGroup
	for index, row := range rows {
		workflow := row.(WorkflowRow).Workflow
		if _, found := runs[workflow.File]; found {
			continue
		}
		group.Go(func() { latest[index], answered[index] = fallbacks.latestRun(workflow) })
	}
	group.Wait()
	values := map[string]any{}
	for index, row := range rows {
		if answered[index] {
			values[row.Key()] = latest[index]
		}
	}
	return values, nil
}

// latestRunFallbacks answers the Last run of a workflow that is missing from its repository's
// recent runs, and remembers each answer, including that the workflow never ran, so that a
// refresh does not ask again for a workflow that has not had a run in a long time.
type latestRunFallbacks struct {
	provider Provider
	// now tells the time that an answer's age is measured against.
	now func() time.Time
	// slots bounds the lookups in flight across all repositories.
	slots   slots
	mutex   sync.Mutex
	answers map[string]latestRunAnswer
}

// latestRunAnswerLifetime is how long an answer is reused before the provider is asked again.
const latestRunAnswerLifetime = time.Hour

// concurrentLatestRunLookups bounds the lookups of workflows that are missing from the recent
// runs, because each one is a request and a repository can have many such workflows.
const concurrentLatestRunLookups = 8

type latestRunAnswer struct {
	latest   lastRun
	answered time.Time
}

func newLatestRunFallbacks(provider Provider) *latestRunFallbacks {
	return &latestRunFallbacks{
		provider: provider,
		now:      time.Now,
		slots:    newSlots(concurrentLatestRunLookups),
		answers:  map[string]latestRunAnswer{},
	}
}

// latestRun is the workflow's last run. It reports false when the lookup failed, which is not
// remembered, so that the next refresh tries again.
func (fallbacks *latestRunFallbacks) latestRun(workflow Workflow) (lastRun, bool) {
	key := WorkflowRow{Workflow: workflow}.Key()
	fallbacks.mutex.Lock()
	known, remembered := fallbacks.answers[key]
	fallbacks.mutex.Unlock()
	if remembered && fallbacks.now().Sub(known.answered) < latestRunAnswerLifetime {
		return known.latest, true
	}
	release := fallbacks.slots.hold()
	run, exists, err := fallbacks.provider.LatestRun(workflow)
	release()
	if err != nil {
		return lastRun{}, false
	}
	latest := lastRun{Run: run, Exists: exists}
	fallbacks.mutex.Lock()
	fallbacks.answers[key] = latestRunAnswer{latest: latest, answered: fallbacks.now()}
	fallbacks.mutex.Unlock()
	return latest, true
}

func lastRunSegments(data any) []ui.Segment {
	latest, loaded := data.(lastRun)
	switch {
	case !loaded:
		return []ui.Segment{{Text: "…", Style: ui.DimStyle}}
	case !latest.Exists:
		return []ui.Segment{{Text: "never", Style: ui.DimStyle}}
	}
	return ui.PlainSegments(latest.Run.Status.mark() + " " + ageText(latest.Run.startedAt()))
}
