package workflows

import (
	"errors"
	"fmt"
	"slices"

	"github.com/ghmeier/pr-tui/internal/plugin"
)

// The kinds of event the runs and workflows sections report, for plugins that subscribe to
// them. Every recent run that a runs or workflows section covers reports them, whatever the
// section's status filter and limit are, under the board name of the plugin. A run that is skipped reports
// nothing, because it never did anything.
const (
	EventRunStarted   = "run_started"
	EventRunSucceeded = "run_succeeded"
	EventRunFailed    = "run_failed"
	EventRunCancelled = "run_cancelled"
)

// runFeedLimit is how many recent runs of each repository the feed asks for. It is not a
// section's limit, because a section that filters by status or lists few runs would otherwise
// miss runs that start and finish between two polls.
const runFeedLimit = 50

// runFeed reports what happens to the runs that the runs and workflows sections cover. It is
// one feed for all of them, so that a run that two sections cover is reported once, and a run
// that leaves a section's rows is still reported finishing. It has none when no section lists
// runs or workflows.
func runFeed(provider Provider, sections []section) (plugin.Feed, bool) {
	var covering []section
	var repositories []Repository
	for _, configured := range sections {
		if configured.kind == sectionKindMergeQueue {
			continue
		}
		covering = append(covering, configured)
		for _, repository := range configured.repositories {
			if !slices.Contains(repositories, repository) {
				repositories = append(repositories, repository)
			}
		}
	}
	if len(covering) == 0 {
		return plugin.Feed{}, false
	}
	return plugin.Feed{Name: pluginName, Poll: func() ([]plugin.Event, error) {
		return pollRuns(provider, covering, repositories)
	}}, true
}

// pollRuns lists the recent runs of every repository and turns the covered ones into events. The
// events keep the order of the repositories, and each repository's come oldest first, because the
// provider lists runs newest first. A repository that cannot be listed does not hold back the
// others: its failure, named by the repository, comes back beside their events.
func pollRuns(provider Provider, covering []section, repositories []Repository) ([]plugin.Event, error) {
	listed, failures := inEachWithFailures(repositories, func(repository Repository) ([]Run, error) {
		return provider.Runs(RunQuery{Repository: repository, Limit: runFeedLimit})
	})
	var events []plugin.Event
	for index, runs := range listed {
		if failures[index] != nil {
			failures[index] = fmt.Errorf("%s: %w", repositories[index].FullName(), failures[index])
		}
		for _, run := range slices.Backward(runs) {
			if slices.ContainsFunc(covering, func(configured section) bool { return configured.coversRun(run) }) {
				events = append(events, eventsOfRun(run)...)
			}
		}
	}
	return events, errors.Join(failures...)
}

// eventsOfRun is the event for the state the run is in. A run that is already finished when
// first seen reports only how it ended, because the earlier state is never listed. The attempt
// is part of the ID, so that a re-run reports its own start and end.
func eventsOfRun(run Run) []plugin.Event {
	kind, text, happenedAt := EventRunStarted, "started on "+run.Branch, run.startedAt()
	if run.Status.finished() {
		happenedAt = run.UpdatedAt
		switch run.Status {
		case RunStatusSucceeded:
			kind, text = EventRunSucceeded, "succeeded"
		case RunStatusFailed:
			kind, text = EventRunFailed, "failed"
		case RunStatusCancelled:
			kind, text = EventRunCancelled, "cancelled"
		default:
			return nil
		}
	}
	row := RunRow{Run: run}
	return []plugin.Event{{
		ID:      fmt.Sprintf("%s#%d/%d/%s", run.Repository.FullName(), run.ID, run.Attempt, kind),
		Board:   pluginName,
		RowKey:  row.Key(),
		Row:     row,
		Kind:    kind,
		Actor:   run.Actor,
		Detail:  run.URL,
		Summary: run.Repository.Name + " " + run.Workflow + ": " + text + " (" + run.Title + ")",
		Time:    happenedAt,
	}}
}
