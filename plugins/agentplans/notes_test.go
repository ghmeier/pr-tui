package agentplans

import (
	"reflect"
	"strings"
	"testing"
	"time"
)

const cannedNotes = `{"entries":[` +
	`{"hash":"d9c82430b8524b2dd7707b35c1b2163e5bf39ca7","date":"2026-12-11T19:48:16-08:00","author":"Garret Meier","doc":"plan/2026-12-11-try.md","text":"Step one landed in #12"},` +
	`{"hash":"0a1b2c3d4e5f60718293a4b5c6d7e8f901234567","date":"2026-12-10T09:05:00-08:00","author":"Avery Quinn","doc":"plan/2026-12-11-try.md","text":"First line of the note\nSecond line of the note"}` +
	`],"total":2}`

func TestNotesInRunsAplLogForTheDocumentAndParsesTheEntries(t *testing.T) {
	apl := installFakeApl(t, false)
	apl.notes = cannedNotes

	notes, err := notesIn("/checkout", "plan/2026-12-11-try.md", 50)

	if err != nil {
		t.Fatal(err)
	}
	expectedCalls := []call{{directory: "/checkout", arguments: []string{"apl", "log", "plan/2026-12-11-try.md", "--json", "-n", "50"}}}
	if !reflect.DeepEqual(apl.calls, expectedCalls) {
		t.Fatalf("calls = %v, expected %v", apl.calls, expectedCalls)
	}
	expected := []note{
		{Hash: "d9c82430b8524b2dd7707b35c1b2163e5bf39ca7", File: "plan/2026-12-11-try.md", Author: "Garret Meier",
			Written: time.Date(2026, 12, 12, 3, 48, 16, 0, time.UTC), Text: "Step one landed in #12"},
		{Hash: "0a1b2c3d4e5f60718293a4b5c6d7e8f901234567", File: "plan/2026-12-11-try.md", Author: "Avery Quinn",
			Written: time.Date(2026, 12, 10, 17, 5, 0, 0, time.UTC), Text: "First line of the note\nSecond line of the note"},
	}
	for index := range notes {
		notes[index].Written = notes[index].Written.UTC()
	}
	if !reflect.DeepEqual(notes, expected) {
		t.Fatalf("notes = %+v, expected %+v", notes, expected)
	}
}

func TestNotesInWithoutADocumentListsEveryDocumentsNotes(t *testing.T) {
	apl := installFakeApl(t, false)
	apl.notes = cannedNotes

	if _, err := notesIn("/checkout", "", 20); err != nil {
		t.Fatal(err)
	}

	expectedCalls := []call{{directory: "/checkout", arguments: []string{"apl", "log", "--json", "-n", "20"}}}
	if !reflect.DeepEqual(apl.calls, expectedCalls) {
		t.Fatalf("calls = %v, expected %v", apl.calls, expectedCalls)
	}
}

func TestNotesInNamesAplLogWhenItsOutputCannotBeRead(t *testing.T) {
	apl := installFakeApl(t, false)
	apl.notes = "not json"

	_, err := notesIn("/checkout", "plan/a.md", 50)

	if err == nil || !strings.Contains(err.Error(), "apl log") {
		t.Fatalf("err = %v", err)
	}
}
