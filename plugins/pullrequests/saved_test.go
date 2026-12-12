package pullrequests

import (
	"encoding/json"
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
