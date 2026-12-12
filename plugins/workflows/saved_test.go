package workflows

import (
	"encoding/json"
	"reflect"
	"testing"

	"github.com/ghmeier/pr-tui/internal/plugin"
)

func TestRowsOfEachSectionKindSurviveBeingSavedAndRestored(t *testing.T) {
	provider := newFakeProvider()
	// The fixture takes its times from the clock, whose monotonic reading and local zone a saved
	// time does not keep, so the expected time is in UTC without the reading.
	queued := provider.queues[storefrontRepository][0]
	queued.EnqueuedAt = queued.EnqueuedAt.Round(0).UTC()
	boards := map[string]struct {
		board plugin.Board
		row   plugin.Row
	}{
		"runs":      {runsBoard(provider, section{title: "Runs"}), RunRow{Run: provider.runs[storefrontRepository][0]}},
		"workflows": {workflowsBoard(provider, section{title: "Workflows"}), WorkflowRow{Workflow: deployWorkflow(provider)}},
		"queue":     {mergeQueueBoard(provider, section{title: "Queue"}), QueueRow{Entry: queued}},
	}

	for name, example := range boards {
		t.Run(name, func(t *testing.T) {
			saved, err := json.Marshal([]plugin.Row{example.row})
			if err != nil {
				t.Fatal(err)
			}

			restored, err := example.board.Restore(saved)

			if err != nil || !reflect.DeepEqual(restored, []plugin.Row{example.row}) {
				t.Fatalf("restored = %+v, err = %v, expected %+v", restored, err, example.row)
			}
		})
	}
}

func TestSavedLastRunValuesAreRestoredToTheTypeTheColumnDraws(t *testing.T) {
	provider := newFakeProvider()
	run := provider.runs[storefrontRepository][0]
	values := map[string]any{"deploy": lastRun{Run: run, Exists: true}, "never": lastRun{}}
	saved, err := json.Marshal(values)
	if err != nil {
		t.Fatal(err)
	}
	var column plugin.Column
	for _, candidate := range workflowsBoard(provider, section{title: "Workflows"}).Columns {
		if candidate.Header == lastRunHeader {
			column = candidate
		}
	}

	restored, err := column.Restore(saved)

	if err != nil || !reflect.DeepEqual(restored, values) {
		t.Fatalf("restored = %+v, err = %v, expected %+v", restored, err, values)
	}
}
