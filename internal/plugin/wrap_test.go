package plugin

import (
	"fmt"
	"slices"
	"strings"
	"testing"

	"github.com/charmbracelet/lipgloss"
	"github.com/muesli/termenv"

	"github.com/ghmeier/pr-tui/internal/plugin/plugintest"
	"github.com/ghmeier/pr-tui/internal/ui"
)

// wrappedMarker is a letter that no header, hint, or ordinary row of these tests draws, so that
// counting it counts the text of the wrapped rows.
const wrappedMarker = "Z"

// wrappingBoard is a board whose name column wraps.
func wrappingBoard(source *rowSource) Board {
	name := nameColumn()
	name.Flexible = false
	name.Wrap = true
	board := groceryBoard(source)
	board.Columns = []Column{name, groupColumn()}
	return board
}

// wrappedText is long enough to take several lines of the narrow screen of these tests.
var wrappedText = strings.Repeat(wrappedMarker, 100)

func tallRow(key string) fakeRow { return fruit(key, wrappedText) }

// wrappingModel shows the rows on a narrow screen, and reports how many lines wrappedText takes
// there.
func wrappingModel(t *testing.T, rows ...Row) (model *Model, wrappedLineCount int) {
	t.Helper()
	model = modelForBoard(t, wrappingBoard(newRowSource(rows...)))
	plugintest.Resize(t, model, 40, 12)
	board := model.current()
	nameWidth := columnWidths(board.drawnColumns(), board.cells(), model.width)[0]
	return model, (len(wrappedText) + nameWidth - 1) / nameWidth
}

func TestWrappingColumnDrawsLongTextOverSeveralLinesAndTheNextRowBelowIt(t *testing.T) {
	model, wrappedLineCount := wrappingModel(t, tallRow("tall-key"), vegetable("short-key", "broccoli"))

	tableLines := tableLines(model)

	if count := strings.Count(strings.Join(tableLines, ""), wrappedMarker); count != len(wrappedText) {
		t.Errorf("drawn %d marker letters, expected %d", count, len(wrappedText))
	}
	headerLine := 0
	if !strings.Contains(tableLines[headerLine+1], "fruit") || !strings.Contains(tableLines[headerLine+1+wrappedLineCount], "broccoli") {
		t.Errorf("the next row is not drawn right below the wrapped one:\n%s", strings.Join(tableLines, "\n"))
	}
}

func TestSelectedWrappedRowIsHighlightedOnAllItsLines(t *testing.T) {
	original := lipgloss.ColorProfile()
	lipgloss.SetColorProfile(termenv.ANSI)
	t.Cleanup(func() { lipgloss.SetColorProfile(original) })
	model, wrappedLineCount := wrappingModel(t, tallRow("tall-key"), vegetable("short-key", "broccoli"))
	const reverseVideo = "\x1b[7m"

	var highlighted, plain []string
	for _, line := range strings.Split(model.View(), "\n") {
		switch {
		case strings.Contains(line, wrappedMarker):
			highlighted = append(highlighted, line)
		case strings.Contains(line, "broccoli"):
			plain = append(plain, line)
		}
	}

	if len(highlighted) != wrappedLineCount {
		t.Fatalf("the wrapped row is drawn on %d lines, expected %d", len(highlighted), wrappedLineCount)
	}
	for _, line := range highlighted {
		if !strings.Contains(line, reverseVideo) {
			t.Errorf("a line of the selected row is not highlighted: %q", line)
		}
	}
	if len(plain) != 1 || strings.Contains(plain[0], reverseVideo) {
		t.Errorf("the row below is highlighted: %q", plain)
	}
}

func TestMovingOntoARowTallerThanTheSpaceLeftScrollsToShowAllOfIt(t *testing.T) {
	var rows []Row
	for position := range 7 {
		rows = append(rows, fruit(fmt.Sprintf("row-%d", position), fmt.Sprintf("apple%d", position)))
	}
	rows = append(rows, tallRow("tall-key"))
	model, _ := wrappingModel(t, rows...)
	for model.current().cursor < len(rows)-1 {
		plugintest.Press(t, model, "down")
	}

	screen := screenText(model)

	if count := strings.Count(screen, wrappedMarker); count != len(wrappedText) {
		t.Errorf("drawn %d marker letters of the selected row, expected %d:\n%s", count, len(wrappedText), screen)
	}
	if strings.Contains(screen, "apple0") {
		t.Errorf("the first row is still drawn although the tall row needed its lines:\n%s", screen)
	}
}

func TestClickOnASecondLineOfAWrappedRowSelectsThatRow(t *testing.T) {
	plugintest.ReplaceClipboard(t, nil)
	plugintest.FreezeClock(t)
	tall := tallRow("tall-key")
	model, _ := wrappingModel(t, tall, vegetable("short-key", "broccoli"))
	plugintest.Press(t, model, "down")
	x, firstLine := cellPosition(model, 0, 0)

	click(t, model, x, firstLine+1)

	if selectedName(t, model) != tall.name {
		t.Fatalf("selected = %q, expected %q", selectedName(t, model), tall.name)
	}
}

func TestWrappedCellBreaksBetweenWordsAndOnlyBreaksAWordWiderThanTheColumn(t *testing.T) {
	words := []string{"alpha", "bravo", "charlie", "delta", "echo", "foxtrot"}
	longWord := strings.Repeat("Q", minimumFlexibleWidth+5)
	columns := []Column{{Header: "Summary", Wrap: true}}
	rows := [][][]ui.Segment{
		{ui.PlainSegments(strings.Join(words, " "))},
		{ui.PlainSegments(longWord)},
	}

	drawn := renderTable(columns, rows, minimumFlexibleWidth, -1, 0, 10)

	var wordsDrawn []string
	var longWordLines []string
	for _, line := range strings.Split(drawn, "\n")[1:] {
		if strings.Contains(line, "Q") {
			longWordLines = append(longWordLines, strings.TrimSpace(line))
			continue
		}
		wordsDrawn = append(wordsDrawn, strings.Fields(line)...)
	}
	if !slices.Equal(wordsDrawn, words) {
		t.Errorf("words drawn = %q, expected the whole words %q", wordsDrawn, words)
	}
	if strings.Join(longWordLines, "") != longWord || len(longWordLines) < 2 {
		t.Errorf("a word wider than the column is drawn as %q, expected it broken over several lines", longWordLines)
	}
}
