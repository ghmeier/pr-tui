package workflows

import (
	"errors"
	"fmt"
	"slices"

	"github.com/ghmeier/pr-tui/internal/plugin"
)

const (
	EventRunStarted   = "run_started"
	EventRunSucceeded = "run_succeeded"
	EventRunFailed    = "run_failed"
	EventRunCancelled = "run_cancelled"
)

const runFeedLimit = 50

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
