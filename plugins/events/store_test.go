package events

import (
	"testing"
	"time"

	"github.com/ghmeier/pr-tui/internal/plugin"
)

func TestStoreLoadsEventsRecordedByAnotherStoreOnTheSameFile(t *testing.T) {
	path := databasePathIn(t)
	recorded := plugin.Event{Board: "pull_requests", RowKey: "storefront#12", Kind: "ci_failed", Summary: "CI failed", Detail: "lint step", Time: time.Now()}
	if err := openedStore(t, path).record([]plugin.Event{recorded}); err != nil {
		t.Fatal(err)
	}

	loaded, err := openedStore(t, path).latest(10)

	if err != nil || len(loaded) != 1 {
		t.Fatalf("loaded = %+v, error = %v", loaded, err)
	}
	if got := loaded[0]; got.Board != recorded.Board || got.RowKey != recorded.RowKey || got.Kind != recorded.Kind ||
		got.Summary != recorded.Summary || got.Detail != recorded.Detail || !got.Time.Equal(recorded.Time) {
		t.Fatalf("loaded %+v, expected %+v", got.Event, recorded)
	}
}

func TestStoreSharesNewEventsBetweenStoresOpenAtTheSameTime(t *testing.T) {
	path := databasePathIn(t)
	first, second := openedStore(t, path), openedStore(t, path)

	if err := first.record([]plugin.Event{{Summary: "from the first", Time: time.Now()}}); err != nil {
		t.Fatal(err)
	}
	if err := second.record([]plugin.Event{{Summary: "from the second", Time: time.Now()}}); err != nil {
		t.Fatal(err)
	}

	loaded, err := first.latest(10)
	if err != nil || len(loaded) != 2 || loaded[0].Summary != "from the second" {
		t.Fatalf("loaded = %+v, error = %v", loaded, err)
	}
}
