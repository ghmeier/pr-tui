package agentplans

import (
	"fmt"
	"strings"
	"testing"
	"time"

	"github.com/ghmeier/pr-tui/internal/plugin"
	"github.com/ghmeier/pr-tui/internal/plugin/plugintest"
)

// recordedNote is an entry of apl log's output.
type recordedNote struct {
	hash, file, text string
	written          time.Time
}

func notesOutput(recorded ...recordedNote) string {
	entries := make([]string, len(recorded))
	for index, entry := range recorded {
		entries[index] = fmt.Sprintf(`{"hash":%q,"date":%q,"author":"Avery Quinn","doc":%q,"text":%q}`,
			entry.hash, entry.written.Format(time.RFC3339), entry.file, entry.text)
	}
	return `{"entries":[` + strings.Join(entries, ",") + `],"total":` + fmt.Sprint(len(entries)) + `}`
}

// notesModel starts the board in a checkout with two documents, with apl printing the notes, and
// moves to the notes pane.
func notesModel(t *testing.T, recorded ...recordedNote) *plugin.Model {
	t.Helper()
	apl := installFakeApl(t, false)
	apl.notes = notesOutput(recorded...)
	checkout := apl.newCheckout(t, "storefront",
		doc{file: "plan/billing.md", kind: "plan", title: "Billing plan", updated: "2026-11-12"},
		doc{file: "plan/search.md", kind: "plan", title: "Search plan", updated: "2026-11-10"})
	model := startedModel(t, checkout)
	plugintest.Press(t, model, "right")
	return model
}

func TestNotesBoardListsNotesNewestFirstEachWithItsDocumentsTitle(t *testing.T) {
	now := time.Date(2026, 12, 10, 9, 0, 0, 0, time.Local)
	older := recordedNote{hash: "aaa111", file: "plan/billing.md", text: "Invoices are done", written: now}
	newer := recordedNote{hash: "bbb222", file: "plan/search.md", text: "Index is rebuilt", written: now.Add(time.Hour)}

	model := notesModel(t, older, newer)

	newerLine, olderLine := lineIndex(model, newer.text), lineIndex(model, older.text)
	if newerLine < 0 || olderLine < newerLine {
		t.Fatalf("notes are missing or out of order:\n%s", strings.Join(screenLines(model), "\n"))
	}
	if line := lineWith(model, newer.text); !strings.Contains(line, "Search plan") || !strings.Contains(line, newer.written.Format("01-02 15:04")) {
		t.Fatalf("line = %q", line)
	}
	if line := lineWith(model, older.text); !strings.Contains(line, "Billing plan") {
		t.Fatalf("line = %q", line)
	}
}

func TestNotesBoardKeepsAplsOrderForNotesWrittenInTheSameSecond(t *testing.T) {
	second := time.Date(2026, 12, 10, 9, 0, 0, 0, time.Local)
	landed := recordedNote{hash: "fff666", file: "plan/billing.md", text: "Step one landed", written: second}
	started := recordedNote{hash: "aaa111", file: "plan/billing.md", text: "Started step one", written: second}

	model := notesModel(t, landed, started)

	landedLine, startedLine := lineIndex(model, landed.text), lineIndex(model, started.text)
	if landedLine < 0 || startedLine < landedLine {
		t.Fatalf("notes are missing or out of order:\n%s", strings.Join(screenLines(model), "\n"))
	}
}

func TestNotesBoardTitlesANoteOfAnUnlistedDocumentWithItsFile(t *testing.T) {
	removed := recordedNote{hash: "ccc333", file: "plan/removed.md", text: "Left behind", written: time.Date(2026, 12, 10, 9, 0, 0, 0, time.Local)}

	model := notesModel(t, removed)

	if line := lineWith(model, removed.text); !strings.Contains(line, removed.file) {
		t.Fatalf("line = %q", line)
	}
}

func TestNotesBoardShowsAMultiLineNoteOnOneLine(t *testing.T) {
	spoken := recordedNote{hash: "ddd444", file: "plan/billing.md", text: "First line\n\nSecond line", written: time.Date(2026, 12, 10, 9, 0, 0, 0, time.Local)}

	model := notesModel(t, spoken)

	if line := lineWith(model, "First line"); !strings.Contains(line, "First line Second line") {
		t.Fatalf("screen:\n%s", strings.Join(screenLines(model), "\n"))
	}
}

func TestEnterOnANoteOpensItsDocumentWithoutTheStatusKey(t *testing.T) {
	written := recordedNote{hash: "eee555", file: "plan/search.md", text: "Index is rebuilt", written: time.Date(2026, 12, 10, 9, 0, 0, 0, time.Local)}
	model := notesModel(t, written)

	plugintest.Press(t, model, "enter")

	if line := lineWith(model, "storefront "+written.file); !strings.Contains(line, "Search plan") {
		t.Fatalf("screen:\n%s", strings.Join(screenLines(model), "\n"))
	}
	if line := lineWith(model, "scroll"); line == "" || strings.Contains(line, "status") {
		t.Fatalf("help = %q", line)
	}
}
