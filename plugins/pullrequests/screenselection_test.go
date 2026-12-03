package pullrequests

import (
	"strings"
	"testing"

	"github.com/ghmeier/pr-tui/internal/plugin/plugintest"
	"github.com/ghmeier/pr-tui/internal/ui"
)

func TestDraggingOverDescriptionLinesCopiesTheirText(t *testing.T) {
	copied := plugintest.ReplaceClipboard(t, nil)
	model := longDescriptionBoard(t)
	shown := strings.Split(view(model), "\n")

	plugintest.Drag(t, model, 0, 1, 0, 3)

	if expected := ui.SelectedText(shown[1:4]); len(*copied) != 1 || (*copied)[0] != expected {
		t.Fatalf("copied = %q, expected %q", *copied, expected)
	}
	if !strings.Contains(view(model), "Copied") {
		t.Fatalf("the copy is not reported:\n%s", view(model))
	}
}

func TestDoubleClickingADescriptionLineCopiesThatLine(t *testing.T) {
	copied := plugintest.ReplaceClipboard(t, nil)
	plugintest.FreezeClock(t)
	model := longDescriptionBoard(t)
	shown := strings.Split(view(model), "\n")

	plugintest.Click(t, model, 0, 1)
	plugintest.Click(t, model, 0, 1)

	if expected := ui.SelectedText(shown[1:2]); len(*copied) != 1 || (*copied)[0] != expected {
		t.Fatalf("copied = %q, expected %q", *copied, expected)
	}
}

func TestClickingADescriptionLineOnceCopiesNothing(t *testing.T) {
	copied := plugintest.ReplaceClipboard(t, nil)
	model := longDescriptionBoard(t)

	plugintest.Click(t, model, 0, 1)

	if len(*copied) != 0 {
		t.Fatalf("copied = %q", *copied)
	}
}

func TestSelectedDescriptionLinesStayHighlightedUntilTheNextKey(t *testing.T) {
	plugintest.ReplaceClipboard(t, nil)
	showColors(t)
	model := longDescriptionBoard(t)

	plugintest.Drag(t, model, 0, 1, 0, 3)
	highlightedAfterDrag := strings.Contains(model.View(), reverseVideo)
	press(t, model, "pgdown")

	if !highlightedAfterDrag || strings.Contains(model.View(), reverseVideo) {
		t.Fatalf("highlighted after the drag = %v, after a key = %v", highlightedAfterDrag, strings.Contains(model.View(), reverseVideo))
	}
}
