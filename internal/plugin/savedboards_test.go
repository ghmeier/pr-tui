package plugin

import (
	"context"
	"encoding/json"
	"errors"
	"maps"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/ghmeier/pr-tui/internal/plugin/plugintest"
	"github.com/ghmeier/pr-tui/internal/ui"
)

// savedRow is a row that survives being saved, which fakeRow does not because its fields are
// not exported.
type savedRow struct {
	ID   string
	Name string
}

func (row savedRow) Key() string { return row.ID }

func savedRowNames(rows ...Row) []string {
	var names []string
	for _, row := range rows {
		names = append(names, row.(savedRow).Name)
	}
	return names
}

func savedGroceries() []Row {
	return []Row{savedRow{ID: "apple-key", Name: "apple"}, savedRow{ID: "broccoli-key", Name: "broccoli"}, savedRow{ID: "cherry-key", Name: "cherry"}}
}

// restorableBoard is a board that saves its rows and the values of its stock column.
func restorableBoard(source *rowSource, stock map[string]any) Board {
	return Board{
		Name:    "saved",
		Title:   "Saved",
		RowNoun: "groceries",
		Load:    source.load,
		Restore: RestoreRows[savedRow],
		Changes: announceChanges,
		Columns: []Column{
			{Header: "Name", Flexible: true, Cell: func(row Row, _ any) []ui.Segment { return plainCell(row.(savedRow).Name) }},
			func() Column {
				column := stockColumn(func([]Row) []Fetch { return []Fetch{stockFor(stock)} })
				column.Restore = RestoreValues[string]
				column.Changes = func(row Row, previous, current any) []Event {
					if previous == current {
						return nil
					}
					return []Event{{RowKey: row.Key(), Kind: "restocked"}}
				}
				return column
			}(),
		},
	}
}

// savedSession is an interactive model of the saved board, as one run of the program has it.
type savedSession struct {
	model    *Model
	recorder *eventRecorder
}

// beginSession builds the interactive model of a run that started at the given time, without
// loading anything.
func beginSession(t *testing.T, board Board, at time.Time) savedSession {
	t.Helper()
	recorder := &eventRecorder{}
	plugin := fakePlugin{name: "fake", setup: func(host *Host) error {
		host.AddBoard(board)
		host.Subscribe(recorder.receive)
		return nil
	}}
	host, err := buildHostAt(t, testConfigurationPath, `plugins = ["fake"]`+"\n", plugin)
	if err != nil {
		t.Fatal(err)
	}
	model, err := host.InteractiveModel()
	if err != nil {
		t.Fatal(err)
	}
	model.now = func() time.Time { return at }
	return savedSession{model: model, recorder: recorder}
}

// finishedSession is a run that loaded the board and then ended, leaving its state behind.
func finishedSession(t *testing.T, board Board, at time.Time) {
	t.Helper()
	session := beginSession(t, board, at)
	plugintest.Start(t, session.model)
	session.model.Shutdown()
}

func savedBoardsPath(directory string) string {
	return filepath.Join(directory, stateFileName("boards", testConfigurationPath))
}

var firstRunTime = time.Date(2026, 3, 10, 9, 0, 0, 0, time.UTC)

func TestRestoredRowsAreShownBeforeTheFirstLoadLandsWithASavedAndRefreshingStatus(t *testing.T) {
	useStateDirectory(t)
	saved := savedGroceries()
	finishedSession(t, restorableBoard(newRowSource(saved...), map[string]any{}), firstRunTime)
	session := beginSession(t, restorableBoard(newRowSource(saved...), map[string]any{}), restartTime)

	session.model.RefreshAll()

	if names := savedRowNames(session.model.current().rows...); !slices.Equal(names, savedRowNames(saved...)) {
		t.Fatalf("rows = %v, expected %v", names, savedRowNames(saved...))
	}
	if status := statusLine(session.model); !strings.Contains(status, "saved "+firstRunTime.Format("15:04")+" · refreshing…") {
		t.Fatalf("status line = %q", status)
	}
}

func TestStatusLineAddsTheDateWhenTheRestoredRowsWereSavedOnAnotherDay(t *testing.T) {
	useStateDirectory(t)
	finishedSession(t, restorableBoard(newRowSource(savedGroceries()...), map[string]any{}), firstRunTime)
	session := beginSession(t, restorableBoard(newRowSource(savedGroceries()...), map[string]any{}), firstRunTime.AddDate(0, 0, 3))

	session.model.RefreshAll()

	if status := statusLine(session.model); !strings.Contains(status, "saved "+firstRunTime.Format("Jan 2 15:04")) {
		t.Fatalf("status line = %q", status)
	}
}

func TestStatusLineIsTheUsualOneOnceTheFirstLoadHasLanded(t *testing.T) {
	useStateDirectory(t)
	finishedSession(t, restorableBoard(newRowSource(savedGroceries()...), map[string]any{}), firstRunTime)
	session := beginSession(t, restorableBoard(newRowSource(savedGroceries()...), map[string]any{}), restartTime)

	plugintest.Start(t, session.model)

	status := statusLine(session.model)
	if !strings.Contains(status, "updated "+restartTime.Format("15:04")) || strings.Contains(status, "saved") {
		t.Fatalf("status line = %q", status)
	}
}

func TestRestoredColumnValuesAreShownBeforeTheFirstLoadLands(t *testing.T) {
	useStateDirectory(t)
	saved := savedGroceries()
	stock := map[string]any{saved[0].Key(): "12 left"}
	finishedSession(t, restorableBoard(newRowSource(saved...), stock), firstRunTime)
	session := beginSession(t, restorableBoard(newRowSource(saved...), stock), restartTime)

	session.model.RefreshAll()

	if shown := stockCell(session.model, 0); shown != stock[saved[0].Key()] {
		t.Fatalf("stock cell = %q, expected %q", shown, stock[saved[0].Key()])
	}
}

func TestFirstLoadAfterARestoreReportsNoChangeEventsForRows(t *testing.T) {
	useStateDirectory(t)
	saved := savedGroceries()
	finishedSession(t, restorableBoard(newRowSource(saved...), map[string]any{}), firstRunTime)
	changed := []Row{saved[0], savedRow{ID: saved[1].Key(), Name: "purple broccoli"}, savedRow{ID: "date-key", Name: "date"}}
	session := beginSession(t, restorableBoard(newRowSource(changed...), map[string]any{}), restartTime)

	plugintest.Start(t, session.model)

	if len(session.recorder.batches) != 0 {
		t.Fatalf("events = %v", session.recorder.batches)
	}
}

func TestFirstLoadAfterARestoreReportsNoChangeEventsForColumnValues(t *testing.T) {
	useStateDirectory(t)
	saved := savedGroceries()
	finishedSession(t, restorableBoard(newRowSource(saved...), map[string]any{saved[0].Key(): "12 left"}), firstRunTime)
	session := beginSession(t, restorableBoard(newRowSource(saved...), map[string]any{saved[0].Key(): "3 left"}), restartTime)

	plugintest.Start(t, session.model)

	if len(session.recorder.batches) != 0 {
		t.Fatalf("events = %v", session.recorder.batches)
	}
}

func TestColumnValueFetchedAfterTheFirstLoadAfterARestoreIsReportedWhenItChanges(t *testing.T) {
	useStateDirectory(t)
	saved := savedGroceries()
	stock := map[string]any{saved[0].Key(): "12 left"}
	finishedSession(t, restorableBoard(newRowSource(saved...), stock), firstRunTime)
	session := beginSession(t, restorableBoard(newRowSource(saved...), stock), restartTime)
	plugintest.Start(t, session.model)
	stock[saved[0].Key()] = "3 left"

	plugintest.Press(t, session.model, "r")

	if kinds := session.recorder.kinds(); !slices.Equal(kinds, []string{"restocked"}) {
		t.Fatalf("kinds = %v", kinds)
	}
}

func TestFirstLoadReplacesRestoredRowsAndKeepsTheCursorOnTheSameKey(t *testing.T) {
	useStateDirectory(t)
	saved := savedGroceries()
	finishedSession(t, restorableBoard(newRowSource(saved...), map[string]any{}), firstRunTime)
	fresh := []Row{savedRow{ID: "date-key", Name: "date"}, saved[2], saved[1]}
	session := beginSession(t, restorableBoard(newRowSource(fresh...), map[string]any{}), restartTime)
	loading := session.model.RefreshAll()
	plugintest.Press(t, session.model, "down")

	plugintest.Settle(t, session.model, loading)

	row, _ := session.model.current().selected()
	if names := savedRowNames(session.model.current().rows...); !slices.Equal(names, savedRowNames(fresh...)) {
		t.Fatalf("rows = %v, expected %v", names, savedRowNames(fresh...))
	}
	if row.Key() != saved[1].Key() {
		t.Fatalf("selected = %q, expected %q", row.Key(), saved[1].Key())
	}
}

func TestFailedFirstLoadWithoutRowsKeepsTheRestoredRowsAndShowsTheFailure(t *testing.T) {
	useStateDirectory(t)
	saved := savedGroceries()
	finishedSession(t, restorableBoard(newRowSource(saved...), map[string]any{}), firstRunTime)
	source := newRowSource()
	source.fail(errorForTests)
	session := beginSession(t, restorableBoard(source, map[string]any{}), restartTime)

	plugintest.Start(t, session.model)

	if names := savedRowNames(session.model.current().rows...); !slices.Equal(names, savedRowNames(saved...)) {
		t.Fatalf("rows = %v, expected %v", names, savedRowNames(saved...))
	}
	if status := statusLine(session.model); !strings.Contains(status, "Refresh failed") {
		t.Fatalf("status line = %q", status)
	}
}

func TestSavedEntryThatFailsToDecodeIsSkippedAndTheBoardShowsLoading(t *testing.T) {
	directory := useStateDirectory(t)
	document := savedBoardsDocument{Format: savedBoardsFormat, Boards: map[string]savedBoard{"saved": {LoadedAt: firstRunTime, Rows: json.RawMessage(`"not rows"`)}}}
	if err := writeAtomically(savedBoardsPath(directory), document); err != nil {
		t.Fatal(err)
	}
	session := beginSession(t, restorableBoard(newRowSource(savedGroceries()...), map[string]any{}), restartTime)

	session.model.RefreshAll()

	if len(session.model.current().rows) != 0 || !strings.Contains(statusLine(session.model), "Loading…") {
		t.Fatalf("rows = %v, status line = %q", session.model.current().rows, statusLine(session.model))
	}
}

func TestLoadWithAnErrorDoesNotSaveItsRows(t *testing.T) {
	directory := useStateDirectory(t)
	source := newRowSource(savedGroceries()...)
	source.fail(errors.New("one repository failed"))

	finishedSession(t, restorableBoard(source, map[string]any{}), firstRunTime)

	if _, err := os.Stat(savedBoardsPath(directory)); !os.IsNotExist(err) {
		t.Fatalf("stat error = %v, expected the file to be missing", err)
	}
}

func TestSuccessfulLoadSavesTheRowsAndTheirLoadTime(t *testing.T) {
	directory := useStateDirectory(t)
	saved := savedGroceries()

	finishedSession(t, restorableBoard(newRowSource(saved...), map[string]any{saved[0].Key(): "12 left"}), firstRunTime)

	text, err := os.ReadFile(savedBoardsPath(directory))
	if err != nil {
		t.Fatal(err)
	}
	var document savedBoardsDocument
	if err := json.Unmarshal(text, &document); err != nil {
		t.Fatal(err)
	}
	entry := document.Boards["saved"]
	if !entry.LoadedAt.Equal(firstRunTime) || len(entry.Rows) == 0 || len(entry.Columns["Stock"]) == 0 {
		t.Fatalf("saved entry = %+v", entry)
	}
}

func TestModelDoesNotShowRowsThatAnEarlierRunSaved(t *testing.T) {
	useStateDirectory(t)
	finishedSession(t, restorableBoard(newRowSource(savedGroceries()...), map[string]any{}), firstRunTime)
	host, err := buildHost(t, `plugins = ["fake"]`+"\n", boardPlugin("fake", restorableBoard(newRowSource(savedGroceries()...), map[string]any{})))
	if err != nil {
		t.Fatal(err)
	}

	model := host.Model()

	if len(model.current().rows) != 0 {
		t.Fatalf("rows = %v", model.current().rows)
	}
}

func TestModelAndPrintOnceDoNotWriteTheStateDirectory(t *testing.T) {
	directory := useStateDirectory(t)
	plugin := boardPlugin("fake", restorableBoard(newRowSource(savedGroceries()...), map[string]any{}))
	host, err := buildHost(t, `plugins = ["fake"]`+"\n", plugin)
	if err != nil {
		t.Fatal(err)
	}
	model := host.Model()

	plugintest.Start(t, model)
	model.Shutdown()
	if err := host.PrintOnce(&strings.Builder{}, 100); err != nil {
		t.Fatal(err)
	}

	if entries, _ := os.ReadDir(directory); len(entries) != 0 {
		t.Fatalf("state directory has %d files", len(entries))
	}
}

func TestToolRowsOfARestoredBoardAreEmptyUntilTheFirstLoadLands(t *testing.T) {
	useStateDirectory(t)
	saved := savedGroceries()
	finishedSession(t, restorableBoard(newRowSource(saved...), map[string]any{}), firstRunTime)
	session := beginSession(t, restorableBoard(newRowSource(saved...), map[string]any{}), restartTime)
	var listed []int
	tool := Tool{Name: "rows", Run: func(call ToolCall) ToolResult {
		listed = append(listed, len(call.Rows("saved")))
		return ToolResult{}
	}}
	callTool := func() {
		request := &toolRequest{context: context.Background(), tool: tool, reply: make(chan toolReply, 1)}
		session.model.runToolCall(request)
	}
	loading := session.model.RefreshAll()

	callTool()
	plugintest.Settle(t, session.model, loading)
	callTool()

	if expected := []int{0, len(saved)}; !slices.Equal(listed, expected) {
		t.Fatalf("rows listed = %v, expected %v", listed, expected)
	}
}

func TestRowReloadAfterAFailedFirstLoadReportsNoChangesSinceTheRestoredRow(t *testing.T) {
	useStateDirectory(t)
	saved := savedGroceries()
	finishedSession(t, restorableBoard(newRowSource(saved...), map[string]any{}), firstRunTime)
	source := newRowSource()
	source.fail(errorForTests)
	board := restorableBoard(source, map[string]any{})
	renamed := savedRow{ID: saved[0].Key(), Name: "green apple"}
	board.Reload = func(Row) (Row, error) { return renamed, nil }
	board.Actions = []Action{{Key: "x", Run: func(selection Selection) Effect { return Effect{RefreshRow: selection.Row} }}}
	session := beginSession(t, board, restartTime)
	plugintest.Start(t, session.model)

	plugintest.Press(t, session.model, "x")

	if len(session.recorder.batches) != 0 {
		t.Fatalf("events = %v", session.recorder.batches)
	}
	if names := savedRowNames(session.model.current().rows...); names[0] != renamed.Name {
		t.Fatalf("rows = %v, expected the reloaded row to be shown", names)
	}
}

// savedDocument reads the boards state file of the test configuration.
func savedDocument(t *testing.T, directory string) savedBoardsDocument {
	t.Helper()
	text, err := os.ReadFile(savedBoardsPath(directory))
	if err != nil {
		t.Fatal(err)
	}
	var document savedBoardsDocument
	if err := json.Unmarshal(text, &document); err != nil {
		t.Fatal(err)
	}
	return document
}

func TestRestoredColumnValueThatNoFetchRefreshedIsNotSavedAgain(t *testing.T) {
	directory := useStateDirectory(t)
	saved := savedGroceries()
	finishedSession(t, restorableBoard(newRowSource(saved...), map[string]any{saved[0].Key(): "12 left", saved[1].Key(): "4 left"}), firstRunTime)
	session := beginSession(t, restorableBoard(newRowSource(saved...), map[string]any{saved[1].Key(): "5 left"}), restartTime)

	plugintest.Start(t, session.model)
	session.model.Shutdown()

	var values map[string]string
	if err := json.Unmarshal(savedDocument(t, directory).Boards["saved"].Columns["Stock"], &values); err != nil {
		t.Fatal(err)
	}
	if expected := map[string]string{saved[1].Key(): "5 left"}; !maps.Equal(values, expected) {
		t.Fatalf("saved values = %v, expected %v", values, expected)
	}
}

// savedGroceriesJSON is what a saved board of groceries looks like in the state file.
func savedGroceriesJSON(t *testing.T, rows ...Row) json.RawMessage {
	t.Helper()
	encoded, err := json.Marshal(rows)
	if err != nil {
		t.Fatal(err)
	}
	return encoded
}

func writeSavedDocument(t *testing.T, directory string, document savedBoardsDocument) {
	t.Helper()
	if err := writeAtomically(savedBoardsPath(directory), document); err != nil {
		t.Fatal(err)
	}
}

func TestSavedRowsWithoutAKeyOrWithARepeatedKeyAreNotRestored(t *testing.T) {
	cases := map[string][]Row{
		"a row without a key": {savedRow{Name: "apple"}},
		"a repeated key":      {savedRow{ID: "apple-key", Name: "apple"}, savedRow{ID: "apple-key", Name: "broccoli"}},
	}
	for name, rows := range cases {
		t.Run(name, func(t *testing.T) {
			directory := useStateDirectory(t)
			entry := savedBoard{LoadedAt: firstRunTime, Rows: savedGroceriesJSON(t, rows...)}
			writeSavedDocument(t, directory, savedBoardsDocument{Format: savedBoardsFormat, Boards: map[string]savedBoard{"saved": entry}})
			session := beginSession(t, restorableBoard(newRowSource(savedGroceries()...), map[string]any{}), restartTime)

			session.model.RefreshAll()

			if len(session.model.current().rows) != 0 {
				t.Fatalf("rows = %v", session.model.current().rows)
			}
		})
	}
}

func TestSavedFileOfAnotherFormatIsIgnored(t *testing.T) {
	directory := useStateDirectory(t)
	entry := savedBoard{LoadedAt: firstRunTime, Rows: savedGroceriesJSON(t, savedGroceries()...)}
	writeSavedDocument(t, directory, savedBoardsDocument{Format: savedBoardsFormat + 1, Boards: map[string]savedBoard{"saved": entry}})
	session := beginSession(t, restorableBoard(newRowSource(savedGroceries()...), map[string]any{}), restartTime)

	session.model.RefreshAll()

	if len(session.model.current().rows) != 0 {
		t.Fatalf("rows = %v", session.model.current().rows)
	}
}

func TestWriteDropsTheEntriesOfBoardsTheConfigurationDoesNotHave(t *testing.T) {
	directory := useStateDirectory(t)
	entry := savedBoard{LoadedAt: firstRunTime, Rows: savedGroceriesJSON(t, savedGroceries()...)}
	writeSavedDocument(t, directory, savedBoardsDocument{Format: savedBoardsFormat, Boards: map[string]savedBoard{"removed": entry}})

	finishedSession(t, restorableBoard(newRowSource(savedGroceries()...), map[string]any{}), restartTime)

	boards := savedDocument(t, directory).Boards
	if _, found := boards["removed"]; found {
		t.Fatalf("boards = %v, expected the entry of the board that is gone to be dropped", slices.Collect(maps.Keys(boards)))
	}
	if _, found := boards["saved"]; !found {
		t.Fatalf("boards = %v, expected the entry of the board that loaded", slices.Collect(maps.Keys(boards)))
	}
}
