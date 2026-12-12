package agentplans

import (
	"strings"
	"testing"

	"github.com/ghmeier/pr-tui/internal/plugin/plugintest"
	"github.com/ghmeier/pr-tui/internal/ui"
)

// rowOf is the terminal row that shows the text.
func rowOf(t *testing.T, lines []string, text string) int {
	t.Helper()
	for row, line := range lines {
		if strings.Contains(line, text) {
			return row
		}
	}
	t.Fatalf("nothing shows %q:\n%s", text, strings.Join(lines, "\n"))
	return 0
}

func TestDraggingOverDocumentLinesCopiesTheirText(t *testing.T) {
	copied := plugintest.ReplaceClipboard(t, nil)
	model, _ := openedDocument(t, framedDoc())
	shown := documentColumn(screenLines(model))
	from, to := rowOf(t, shown, "Framed heading"), rowOf(t, shown, "The body text.")

	plugintest.Drag(t, model, 0, from, 0, to)

	if expected := ui.SelectedText(shown[from : to+1]); len(*copied) != 1 || (*copied)[0] != expected {
		t.Fatalf("copied = %q, expected %q", *copied, expected)
	}
}

func TestDoubleClickingADocumentLineCopiesThatLine(t *testing.T) {
	copied := plugintest.ReplaceClipboard(t, nil)
	plugintest.FreezeClock(t)
	model, _ := openedDocument(t, framedDoc())
	shown := documentColumn(screenLines(model))
	row := rowOf(t, shown, "The body text.")

	plugintest.Click(t, model, 0, row)
	plugintest.Click(t, model, 0, row)

	if expected := ui.SelectedText(shown[row : row+1]); len(*copied) != 1 || (*copied)[0] != expected {
		t.Fatalf("copied = %q, expected %q", *copied, expected)
	}
}

func TestDragStartingInTheNotesPanelCopiesNothing(t *testing.T) {
	copied := plugintest.ReplaceClipboard(t, nil)
	model := openedDocumentWithNotes(t, wideScreen, cannedNotes, nil)
	shown := screenLines(model)
	from, to := rowOf(t, shown, "Step one landed in #12"), rowOf(t, shown, "The body text.")

	plugintest.Drag(t, model, wideScreen-5, from, wideScreen-5, to)

	if len(*copied) != 0 {
		t.Fatalf("copied = %q", *copied)
	}
}
