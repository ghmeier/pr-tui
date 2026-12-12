package agentplans

import (
	"encoding/json"
	"reflect"
	"testing"
)

func TestRowSurvivesBeingSavedAndRestored(t *testing.T) {
	apl := installFakeApl(t, false)
	loaded, err := loadSettingsFor(t, apl.newCheckout(t, "storefront", activePlan()))
	if err != nil {
		t.Fatal(err)
	}
	rows, err := loaded.load()
	if err != nil || len(rows) == 0 {
		t.Fatalf("rows = %v, err = %v", rows, err)
	}
	saved, err := json.Marshal(rows)
	if err != nil {
		t.Fatal(err)
	}

	restored, err := board(loaded).Restore(saved)

	if err != nil || !reflect.DeepEqual(restored, rows) {
		t.Fatalf("restored = %+v, err = %v, expected %+v", restored, err, rows)
	}
}

func TestSavedPlanColumnValuesAreRestoredToTheTypeTheColumnDraws(t *testing.T) {
	linked := map[string]any{"https://example.test/pull/1": linkedDocs{
		{File: "plan/sign-in.md", Type: "plan", Title: "Plan the sign-in form", Status: "active", Tags: []string{"auth"}, Branches: []string{"feature/sign-in"}, PullRequestNumbers: []int{1}},
	}}
	saved, err := json.Marshal(linked)
	if err != nil {
		t.Fatal(err)
	}

	restored, err := settings{}.pullRequestColumn().Restore(saved)

	if err != nil || !reflect.DeepEqual(restored, linked) {
		t.Fatalf("restored = %+v, err = %v, expected %+v", restored, err, linked)
	}
}
