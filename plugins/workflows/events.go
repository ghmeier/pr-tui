package workflows

import (
	"github.com/ghmeier/pr-tui/internal/plugin"
)

// The kinds of event the runs and workflows sections report, for plugins that subscribe to
// them. A run that is skipped reports nothing, because it never did anything.
const (
	EventRunStarted   = "run_started"
	EventRunSucceeded = "run_succeeded"
	EventRunFailed    = "run_failed"
	EventRunCancelled = "run_cancelled"
)

// runChanges reports what happened to a workflow between two looks at the same row. A nil
// previous is a row that had no run before. A run that was already finished when first seen
// reports only how it ended, because the board never saw it start. A re-run keeps its URL, so a
// finished run that is queued or running again has started again.
func runChanges(board string, row plugin.Row, previous *Run, current Run) []plugin.Event {
	sameRun := previous != nil && previous.URL == current.URL
	switch {
	case !current.Status.finished():
		if sameRun && !previous.Status.finished() {
			return nil
		}
		return []plugin.Event{eventAboutRun(board, row, current, EventRunStarted, "started on "+current.Branch)}
	case sameRun && previous.Status.finished():
		return nil
	}
	switch current.Status {
	case RunStatusSucceeded:
		return []plugin.Event{eventAboutRun(board, row, current, EventRunSucceeded, "succeeded")}
	case RunStatusFailed:
		return []plugin.Event{eventAboutRun(board, row, current, EventRunFailed, "failed")}
	case RunStatusCancelled:
		return []plugin.Event{eventAboutRun(board, row, current, EventRunCancelled, "cancelled")}
	}
	return nil
}

func eventAboutRun(board string, row plugin.Row, run Run, kind, text string) plugin.Event {
	return plugin.Event{
		Board:   board,
		RowKey:  row.Key(),
		Row:     row,
		Kind:    kind,
		Actor:   run.Actor,
		Detail:  run.URL,
		Summary: run.Repository.Name + " " + run.Workflow + ": " + text + " (" + run.Title + ")",
	}
}

// lastRunChanges is the Changes of the Last run column. A workflow that has never run has no
// previous run to compare with.
func lastRunChanges(board string) func(row plugin.Row, previous, current any) []plugin.Event {
	return func(row plugin.Row, previous, current any) []plugin.Event {
		after, loaded := current.(lastRun)
		if !loaded || !after.exists {
			return nil
		}
		before, _ := previous.(lastRun)
		if !before.exists {
			return runChanges(board, row, nil, after.run)
		}
		return runChanges(board, row, &before.run, after.run)
	}
}
