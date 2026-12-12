package pullrequests

import (
	"encoding/json"
	"path/filepath"
	"reflect"
	"testing"

	"github.com/ghmeier/pr-tui/internal/plugin"
)

func TestRowSurvivesBeingSavedAndRestored(t *testing.T) {
	row := rowFor(newFakeProvider().pullRequest(3))
	row.TeamMembers = []string{"alice", "bob"}
	row.Checkout = "/clones/billing"
	row.AgentsMayChange = true
	saved, err := json.Marshal([]plugin.Row{row})
	if err != nil {
		t.Fatal(err)
	}

	restored, err := plugin.RestoreRows[Row](saved)

	if err != nil || !reflect.DeepEqual(restored, []plugin.Row{row}) {
		t.Fatalf("restored = %+v, err = %v, expected %+v", restored, err, row)
	}
}

func TestSavedColumnValuesAreRestoredToTheTypesTheColumnsDraw(t *testing.T) {
	provider := newFakeProvider()
	url := provider.pullRequest(1).URL
	valuesByHeader := map[string]map[string]any{
		linesHeader: {url: provider.lineCounts[url]},
		StateColumn: {url: provider.ciStates[url]},
	}

	for _, column := range (&pullRequestBoard{}).columns() {
		values, wanted := valuesByHeader[column.Header]
		if !wanted {
			continue
		}
		saved, err := json.Marshal(values)
		if err != nil {
			t.Fatal(err)
		}

		restored, err := column.Restore(saved)

		if err != nil || !reflect.DeepEqual(restored, values) {
			t.Fatalf("%s restored = %+v, err = %v, expected %+v", column.Header, restored, err, values)
		}
		delete(valuesByHeader, column.Header)
	}
	if len(valuesByHeader) != 0 {
		t.Fatalf("columns without a Restore: %v", valuesByHeader)
	}
}

func TestRestoredRowsFollowTheCurrentCheckoutAndAgentTiers(t *testing.T) {
	row := rowFor(newFakeProvider().pullRequest(3))
	row.Checkout = "/clones-of-the-last-session/" + row.PullRequest.Repository.Name
	row.AgentsMayChange = true
	saved, err := json.Marshal([]plugin.Row{row})
	if err != nil {
		t.Fatal(err)
	}
	board := &pullRequestBoard{settings: boardSettings{CloneRoot: "/clones-now", AgentTiers: nil}}

	restored, err := board.restoreRows(saved)

	if err != nil || len(restored) != 1 {
		t.Fatalf("restored = %+v, err = %v", restored, err)
	}
	if got := restored[0].(Row); got.AgentsMayChange || got.Checkout != filepath.Join("/clones-now", row.PullRequest.Repository.Name) {
		t.Fatalf("restored row = %+v", got)
	}
}
