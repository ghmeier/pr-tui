package plugin

import (
	"slices"
	"testing"

	"github.com/ghmeier/pr-tui/internal/plugin/plugintest"
)

// vegetablesFirst puts the vegetables before everything else.
func vegetablesFirst(row Row) int {
	if row.(fakeRow).group == "vegetable" {
		return 0
	}
	return 1
}

// mixedGroceries have vegetables between and after the fruit, so sections change the order.
func mixedGroceries() []Row {
	return []Row{
		fruit("apple-key", "apple"), vegetable("broccoli-key", "broccoli"), fruit("cherry-key", "cherry"),
		fruit("date-key", "date"), vegetable("eggplant-key", "eggplant"),
	}
}

func visibleKeys(model *Model) []string {
	var keys []string
	for _, row := range model.current().visible {
		keys = append(keys, row.Key())
	}
	return keys
}

func keysOf(rows ...Row) []string {
	var keys []string
	for _, row := range rows {
		keys = append(keys, row.Key())
	}
	return keys
}

// batchColumn is a stock column whose value, a batch name, is what Group clusters on.
func batchColumn(batches map[string]any) Column {
	column := stockColumn(func([]Row) []Fetch { return []Fetch{stockFor(batches)} })
	column.Group = func(_ Row, data any) string {
		batch, _ := data.(string)
		return batch
	}
	return column
}

func TestBoardShowsRowsBySectionAndKeepsLoadOrderWithinASection(t *testing.T) {
	rows := mixedGroceries()
	board := groceryBoard(newRowSource(rows...))
	board.Section = vegetablesFirst

	model := modelForBoard(t, board)

	expected := keysOf(rows[1], rows[4], rows[0], rows[2], rows[3])
	if actual := visibleKeys(model); !slices.Equal(actual, expected) {
		t.Fatalf("shown = %v, expected %v", actual, expected)
	}
}

func TestBoardWithoutASectionShowsRowsInLoadOrder(t *testing.T) {
	rows := mixedGroceries()

	model := modelForBoard(t, groceryBoard(newRowSource(rows...)))

	if actual := visibleKeys(model); !slices.Equal(actual, keysOf(rows...)) {
		t.Fatalf("shown = %v, expected %v", actual, keysOf(rows...))
	}
}

func TestGroupColumnClustersRowsWithinASectionOnceItsDataArrives(t *testing.T) {
	rows := mixedGroceries()
	board := groceryBoard(newRowSource(rows...))
	board.Section = vegetablesFirst
	board.Columns = append(board.Columns, batchColumn(map[string]any{
		rows[0].Key(): "first", rows[1].Key(): "first", rows[2].Key(): "second", rows[3].Key(): "first", rows[4].Key(): "second",
	}))
	host, err := buildHost(t, `plugins = ["fake"]`, boardPlugin("fake", board))
	if err != nil {
		t.Fatal(err)
	}
	model := host.Model()

	_, fetching := model.Update(loadedMessage{board: 0, rows: rows})
	before := visibleKeys(model)
	plugintest.Settle(t, model, fetching)

	// The "first" batch spans both sections, but each row only joins the rows of its own section.
	if expected := keysOf(rows[1], rows[4], rows[0], rows[2], rows[3]); !slices.Equal(before, expected) {
		t.Fatalf("before the data = %v, expected %v", before, expected)
	}
	if expected := keysOf(rows[1], rows[4], rows[0], rows[3], rows[2]); !slices.Equal(visibleKeys(model), expected) {
		t.Fatalf("after the data = %v, expected %v", visibleKeys(model), expected)
	}
}

func TestGroupColumnLeavesRowsWithoutAGroupWhereTheyWere(t *testing.T) {
	rows := mixedGroceries()
	board := groceryBoard(newRowSource(rows...))
	board.Columns = append(board.Columns, batchColumn(map[string]any{rows[0].Key(): "batch", rows[4].Key(): "batch"}))

	model := modelForBoard(t, board)

	if expected := keysOf(rows[0], rows[4], rows[1], rows[2], rows[3]); !slices.Equal(visibleKeys(model), expected) {
		t.Fatalf("shown = %v, expected %v", visibleKeys(model), expected)
	}
}

func TestCursorStaysOnTheSameRowWhenColumnDataMovesIt(t *testing.T) {
	rows := mixedGroceries()
	board := groceryBoard(newRowSource(rows...))
	board.Columns = append(board.Columns, batchColumn(map[string]any{rows[0].Key(): "batch", rows[3].Key(): "batch"}))
	host, err := buildHost(t, `plugins = ["fake"]`, boardPlugin("fake", board))
	if err != nil {
		t.Fatal(err)
	}
	model := host.Model()
	_, fetching := model.Update(loadedMessage{board: 0, rows: rows})
	plugintest.Press(t, model, "down", "down", "down")
	selectedBefore, _ := model.current().selected()

	plugintest.Settle(t, model, fetching)

	selectedAfter, _ := model.current().selected()
	if selectedBefore.Key() != rows[3].Key() || selectedAfter.Key() != rows[3].Key() {
		t.Fatalf("selected before = %q, after = %q, expected %q both times", selectedBefore.Key(), selectedAfter.Key(), rows[3].Key())
	}
}

func TestCursorStaysOnTheSameRowWhenAReloadChangesItsSection(t *testing.T) {
	rows := mixedGroceries()
	source := newRowSource(rows...)
	board := groceryBoard(source)
	board.Section = vegetablesFirst
	model := modelForBoard(t, board)
	plugintest.Press(t, model, "down", "down")
	selectedBefore, _ := model.current().selected()
	changed := vegetable(selectedBefore.Key(), "apple")
	reordered := slices.Clone(rows)
	reordered[0] = changed

	plugintest.Send(t, model, loadedMessage{board: 0, generation: 1, rows: reordered})

	selectedAfter, _ := model.current().selected()
	if selectedAfter.Key() != selectedBefore.Key() || model.current().cursor != 0 {
		t.Fatalf("selected = %q at %d, expected %q at 0", selectedAfter.Key(), model.current().cursor, selectedBefore.Key())
	}
}
