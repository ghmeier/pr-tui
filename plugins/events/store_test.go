package events

import (
	"database/sql"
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

func TestStoreKeepsWhoDidIt(t *testing.T) {
	recorded := plugin.Event{Kind: "commented", Actor: "reviewer", Summary: "storefront #12: reviewer commented", Time: time.Now()}
	history := openedStore(t, databasePathIn(t))
	if err := history.record([]plugin.Event{recorded}); err != nil {
		t.Fatal(err)
	}

	loaded, err := history.latest(10)

	if err != nil || len(loaded) != 1 || loaded[0].Actor != recorded.Actor {
		t.Fatalf("loaded = %+v, error = %v", loaded, err)
	}
}

func TestStoreKeepsAnEventWithTheSameIDOnlyOnceEvenFromAnotherStore(t *testing.T) {
	path := databasePathIn(t)
	repeated := plugin.Event{ID: "comment-1", Summary: "reviewer commented", Time: time.Now()}
	if err := openedStore(t, path).record([]plugin.Event{repeated}); err != nil {
		t.Fatal(err)
	}
	other := openedStore(t, path)

	if err := other.record([]plugin.Event{repeated, {ID: "comment-2", Summary: "second", Time: time.Now()}}); err != nil {
		t.Fatal(err)
	}

	loaded, err := other.latest(10)
	if err != nil || len(loaded) != 2 {
		t.Fatalf("loaded = %+v, error = %v", loaded, err)
	}
}

func TestStoreKeepsEveryEventThatHasNoID(t *testing.T) {
	history := openedStore(t, databasePathIn(t))
	unnamed := plugin.Event{Summary: "CI failed", Time: time.Now()}

	if err := history.record([]plugin.Event{unnamed, unnamed}); err != nil {
		t.Fatal(err)
	}

	loaded, err := history.latest(10)
	if err != nil || len(loaded) != 2 {
		t.Fatalf("loaded = %+v, error = %v", loaded, err)
	}
}

func TestStoreOpensADatabaseMadeBeforeEventsHadAnActor(t *testing.T) {
	path := databasePathIn(t)
	old, err := sql.Open("sqlite", path)
	if err != nil {
		t.Fatal(err)
	}
	kept := plugin.Event{Kind: "ci_failed", Summary: "CI failed"}
	_, err = old.Exec(`CREATE TABLE events (id INTEGER PRIMARY KEY, time INTEGER NOT NULL, board TEXT NOT NULL, row_key TEXT NOT NULL, kind TEXT NOT NULL, summary TEXT NOT NULL, detail TEXT NOT NULL)`)
	if err == nil {
		_, err = old.Exec(`INSERT INTO events (time, board, row_key, kind, summary, detail) VALUES (1, '', '', ?, ?, '')`, kept.Kind, kept.Summary)
	}
	old.Close()
	if err != nil {
		t.Fatal(err)
	}

	history := openedStore(t, path)
	recorded := plugin.Event{ID: "comment-1", Actor: "reviewer", Summary: "reviewer commented", Time: time.Now()}
	if err := history.record([]plugin.Event{recorded}); err != nil {
		t.Fatal(err)
	}

	loaded, err := history.latest(10)
	if err != nil || len(loaded) != 2 || loaded[0].Actor != recorded.Actor || loaded[1].Summary != kept.Summary {
		t.Fatalf("loaded = %+v, error = %v", loaded, err)
	}
}

func TestStoreKeepsEventsWithTheSameIDOnDifferentBoards(t *testing.T) {
	history := openedStore(t, databasePathIn(t))
	first := plugin.Event{ID: "42", Board: "pull_requests", Summary: "first", Time: time.Now()}
	second := plugin.Event{ID: "42", Board: "workflows", Summary: "second", Time: time.Now()}

	if err := history.record([]plugin.Event{first, second}); err != nil {
		t.Fatal(err)
	}

	loaded, err := history.latest(10)
	if err != nil || len(loaded) != 2 {
		t.Fatalf("loaded = %+v, error = %v", loaded, err)
	}
}
