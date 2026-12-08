package events

import (
	"bytes"
	"flag"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/charmbracelet/x/ansi"

	"github.com/ghmeier/pr-tui/internal/config/configtest"
	"github.com/ghmeier/pr-tui/internal/plugin"
	"github.com/ghmeier/pr-tui/internal/plugin/plugintest"
	"github.com/ghmeier/pr-tui/internal/ui"
)

// itemRow is a row of the board that reports events.
type itemRow string

func (row itemRow) Key() string { return string(row) }

// reporter is a plugin whose board reports an event for every row that appears.
type reporter struct {
	mutex sync.Mutex
	items []plugin.Row
}

func (source *reporter) set(count int) {
	source.mutex.Lock()
	defer source.mutex.Unlock()
	source.items = nil
	for number := 1; number <= count; number++ {
		source.items = append(source.items, itemRow(fmt.Sprintf("item %03d", number)))
	}
}

func (source *reporter) Name() string { return "reporter" }

func (*reporter) Flags(*flag.FlagSet) {}

func (source *reporter) Setup(host *plugin.Host) error {
	host.AddBoard(plugin.Board{
		Name:  "items",
		Title: "Items",
		Load: func() ([]plugin.Row, error) {
			source.mutex.Lock()
			defer source.mutex.Unlock()
			return source.items, nil
		},
		Columns: []plugin.Column{{Header: "Item", Cell: func(row plugin.Row, _ any) []ui.Segment {
			return ui.PlainSegments(row.Key())
		}}},
		Changes: func(previous, current plugin.Row) []plugin.Event {
			if previous != nil || current == nil {
				return nil
			}
			return []plugin.Event{{RowKey: current.Key(), Kind: "added", Summary: current.Key() + " appeared"}}
		},
	})
	return nil
}

// databasePathIn is a database path in a directory that the test owns.
func databasePathIn(t *testing.T) string {
	t.Helper()
	return filepath.Join(t.TempDir(), "events.db")
}

// configurationText enables the reporter and the events plugin, with the given database and the
// extra lines in the [events] table.
func configurationText(t *testing.T, databasePath, extraSettings string) string {
	t.Helper()
	return fmt.Sprintf("plugins = [\"reporter\", \"events\"]\n[events]\ndatabase = %q\n%s\n", databasePath, extraSettings)
}

// openedStore opens a store on the path and closes it when the test ends.
func openedStore(t *testing.T, path string) *store {
	t.Helper()
	opened, err := openStore(path)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { opened.database.Close() })
	return opened
}

// printedAfterSetup sets up the plugin on the database and returns what the events board prints.
func printedAfterSetup(t *testing.T, databasePath, extraSettings string) string {
	t.Helper()
	host, err := plugin.NewHost("config.toml", configtest.Load(t, configurationText(t, databasePath, extraSettings)), []plugin.Plugin{&reporter{}, &eventsPlugin{}})
	if err != nil {
		t.Fatal(err)
	}
	var out bytes.Buffer
	if err := host.PrintOnce(&out, 200); err != nil {
		t.Fatal(err)
	}
	return out.String()
}

// eventsAfterLoads loads the reporter's board with each of the counts of items in turn and returns
// the lines that the events board prints.
func eventsAfterLoads(t *testing.T, counts ...int) []string {
	t.Helper()
	source := &reporter{}
	file := configtest.Load(t, configurationText(t, databasePathIn(t), ""))
	host, err := plugin.NewHost("config.toml", file, []plugin.Plugin{source, &eventsPlugin{}})
	if err != nil {
		t.Fatal(err)
	}
	model := host.Model()
	for position, count := range counts {
		source.set(count)
		if position == 0 {
			plugintest.Start(t, model)
		} else {
			plugintest.Press(t, model, "r")
		}
	}

	var out bytes.Buffer
	if err := host.PrintOnce(&out, 200); err != nil {
		t.Fatal(err)
	}
	var printed []string
	for _, line := range strings.Split(out.String(), "\n") {
		if strings.Contains(line, "appeared") {
			printed = append(printed, line)
		}
	}
	return printed
}

func TestEventsBoardListsTheOldestEventFirst(t *testing.T) {
	printed := eventsAfterLoads(t, 0, 2, 3)

	if len(printed) != 3 {
		t.Fatalf("lines = %v", printed)
	}
	for position, expected := range []string{"item 001", "item 002", "item 003"} {
		if !strings.Contains(printed[position], expected) {
			t.Fatalf("line %d = %q, expected it to name %s", position, printed[position], expected)
		}
	}
}

func TestEventsBoardKeepsOnlyTheLatestFiveHundredEvents(t *testing.T) {
	printed := eventsAfterLoads(t, 0, 600)

	if len(printed) != capacity {
		t.Fatalf("kept %d events, expected %d", len(printed), capacity)
	}
	if !strings.Contains(printed[0], "item 101") || !strings.Contains(printed[len(printed)-1], "item 600") {
		t.Fatalf("first = %q, last = %q", printed[0], printed[len(printed)-1])
	}
}

func TestEventsBoardShowsAnEventWhenTheReportingBoardLoadsItsRow(t *testing.T) {
	source := &reporter{}
	file := configtest.Load(t, configurationText(t, databasePathIn(t), ""))
	host, err := plugin.NewHost("config.toml", file, []plugin.Plugin{source, &eventsPlugin{}})
	if err != nil {
		t.Fatal(err)
	}
	model := host.Model()
	source.set(0)
	plugintest.Start(t, model)
	source.set(1)

	plugintest.Press(t, model, "r", "tab")

	if shown := ansi.Strip(model.View()); !strings.Contains(shown, "item 001 appeared") {
		t.Fatalf("the events board shows %q", shown)
	}
}

func TestEventsBoardShowsEventsRecordedBeforeThePluginWasSetUp(t *testing.T) {
	path := databasePathIn(t)
	earlier := plugin.Event{Board: "items", Kind: "added", Summary: "recorded by an earlier run", Time: time.Now()}
	if err := openedStore(t, path).record([]plugin.Event{earlier}); err != nil {
		t.Fatal(err)
	}

	printed := printedAfterSetup(t, path, "")

	if !strings.Contains(printed, earlier.Summary) {
		t.Fatalf("the events board prints %q", printed)
	}
}

func TestEventsBoardDeletesEventsOlderThanKeepDaysAndKeepsNewerOnes(t *testing.T) {
	path := databasePathIn(t)
	old := plugin.Event{Board: "items", Summary: "forty days old", Time: time.Now().AddDate(0, 0, -40)}
	recent := plugin.Event{Board: "items", Summary: "ten days old", Time: time.Now().AddDate(0, 0, -10)}
	if err := openedStore(t, path).record([]plugin.Event{old, recent}); err != nil {
		t.Fatal(err)
	}

	printed := printedAfterSetup(t, path, "keep_days = 30")

	if strings.Contains(printed, old.Summary) || !strings.Contains(printed, recent.Summary) {
		t.Fatalf("the events board prints %q", printed)
	}
}

func TestEventsBoardKeepsEveryEventWhenKeepDaysIsZero(t *testing.T) {
	path := databasePathIn(t)
	old := plugin.Event{Board: "items", Summary: "a year old", Time: time.Now().AddDate(-1, 0, 0)}
	if err := openedStore(t, path).record([]plugin.Event{old}); err != nil {
		t.Fatal(err)
	}

	printed := printedAfterSetup(t, path, "keep_days = 0")

	if !strings.Contains(printed, old.Summary) {
		t.Fatalf("the events board prints %q", printed)
	}
}

func TestEventsBoardReportsAFailureToSaveEventsOnItsNextLoad(t *testing.T) {
	source := &reporter{}
	path := databasePathIn(t)
	host, err := plugin.NewHost("config.toml", configtest.Load(t, configurationText(t, path, "")), []plugin.Plugin{source, &eventsPlugin{}})
	if err != nil {
		t.Fatal(err)
	}
	model := host.Model()
	source.set(0)
	plugintest.Start(t, model)
	if _, err := openedStore(t, path).database.Exec("DROP TABLE events"); err != nil {
		t.Fatal(err)
	}
	source.set(1)

	plugintest.Press(t, model, "r", "tab")

	if shown := ansi.Strip(model.View()); !strings.Contains(shown, "cannot save events") {
		t.Fatalf("the events board shows %q", shown)
	}
}

func TestEventsBoardShowsAFailureToOpenTheDatabaseNamingIt(t *testing.T) {
	blocker := filepath.Join(t.TempDir(), "file")
	if err := os.WriteFile(blocker, nil, 0o600); err != nil {
		t.Fatal(err)
	}
	path := filepath.Join(blocker, "events.db")
	host, err := plugin.NewHost("config.toml", configtest.Load(t, configurationText(t, path, "")), []plugin.Plugin{&reporter{}, &eventsPlugin{}})
	if err != nil {
		t.Fatal(err)
	}
	model := host.Model()

	plugintest.Start(t, model)
	plugintest.Press(t, model, "tab")

	const expected = "cannot create the directory of the events database"
	if shown := ansi.Strip(model.View()); !strings.Contains(shown, expected) {
		t.Fatalf("the events board shows %q, expected it to say %q", shown, expected)
	}
}

func TestSettingUpThePluginLeavesTheDatabaseUncreatedUntilTheBoardFirstLoads(t *testing.T) {
	path := databasePathIn(t)
	host, err := plugin.NewHost("config.toml", configtest.Load(t, configurationText(t, path, "")), []plugin.Plugin{&reporter{}, &eventsPlugin{}})
	if err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(filepath.Dir(path)); err != nil {
		t.Fatal(err)
	}
	if entries, err := os.ReadDir(filepath.Dir(path)); err != nil || len(entries) != 0 {
		t.Fatalf("after setup the directory holds %v, err = %v", entries, err)
	}

	plugintest.Start(t, host.Model())

	if _, err := os.Stat(path); err != nil {
		t.Fatalf("after the first load: %v", err)
	}
}

func TestEventsBoardDeletesOldEventsAgainWhenMoreThanADayHasPassedSinceItLastDid(t *testing.T) {
	path := databasePathIn(t)
	clock := time.Now()
	host, err := plugin.NewHost("config.toml", configtest.Load(t, configurationText(t, path, "keep_days = 30")),
		[]plugin.Plugin{&reporter{}, &eventsPlugin{now: func() time.Time { return clock }}})
	if err != nil {
		t.Fatal(err)
	}
	model := host.Model()
	plugintest.Start(t, model)
	old := plugin.Event{Board: "items", Summary: "thirty-one days old", Time: clock.AddDate(0, 0, -31)}
	if err := openedStore(t, path).record([]plugin.Event{old}); err != nil {
		t.Fatal(err)
	}

	plugintest.Press(t, model, "tab", "r")
	if shown := ansi.Strip(model.View()); !strings.Contains(shown, old.Summary) {
		t.Fatalf("within the day the events board shows %q, expected it to keep %q", shown, old.Summary)
	}
	clock = clock.Add(pruneInterval + time.Minute)
	plugintest.Press(t, model, "r")

	if shown := ansi.Strip(model.View()); strings.Contains(shown, old.Summary) {
		t.Fatalf("after a day the events board shows %q, expected %q to be deleted", shown, old.Summary)
	}
}

func TestEventsBoardStillLoadsEventsAndShowsTheFailureWhenOldEventsCannotBeDeleted(t *testing.T) {
	path := databasePathIn(t)
	old := plugin.Event{Board: "items", Summary: "forty days old", Time: time.Now().AddDate(0, 0, -40)}
	history := openedStore(t, path)
	if err := history.record([]plugin.Event{old}); err != nil {
		t.Fatal(err)
	}
	if _, err := history.database.Exec("CREATE TRIGGER keep_events BEFORE DELETE ON events BEGIN SELECT RAISE(ABORT, 'deleting is not allowed'); END"); err != nil {
		t.Fatal(err)
	}
	host, err := plugin.NewHost("config.toml", configtest.Load(t, configurationText(t, path, "keep_days = 30")), []plugin.Plugin{&reporter{}, &eventsPlugin{}})
	if err != nil {
		t.Fatal(err)
	}
	model := host.Model()
	plugintest.Start(t, model)

	plugintest.Press(t, model, "tab")

	if shown := ansi.Strip(model.View()); !strings.Contains(shown, old.Summary) {
		t.Fatalf("the events board shows %q, expected it to still list %q", shown, old.Summary)
	}

	plugintest.Press(t, model, "r")

	if shown := ansi.Strip(model.View()); !strings.Contains(shown, "cannot delete old events") {
		t.Fatalf("the events board shows %q, expected the failure to delete old events", shown)
	}
}

func TestEventsBoardShowsNewEventsAfterOneFailedDeleteAndRetriesTheDeleteAnHourLater(t *testing.T) {
	path := databasePathIn(t)
	clock := time.Now()
	old := plugin.Event{Board: "items", Summary: "forty days old", Time: clock.AddDate(0, 0, -40)}
	history := openedStore(t, path)
	if err := history.record([]plugin.Event{old}); err != nil {
		t.Fatal(err)
	}
	if _, err := history.database.Exec("CREATE TRIGGER keep_events BEFORE DELETE ON events BEGIN SELECT RAISE(ABORT, 'deleting is not allowed'); END"); err != nil {
		t.Fatal(err)
	}
	source := &reporter{}
	host, err := plugin.NewHost("config.toml", configtest.Load(t, configurationText(t, path, "keep_days = 30")),
		[]plugin.Plugin{source, &eventsPlugin{now: func() time.Time { return clock }}})
	if err != nil {
		t.Fatal(err)
	}
	model := host.Model()
	plugintest.Start(t, model)
	plugintest.Press(t, model, "tab", "r")
	if shown := ansi.Strip(model.View()); !strings.Contains(shown, "cannot delete old events") {
		t.Fatalf("the events board shows %q, expected the failure to delete old events once", shown)
	}

	source.set(1)
	plugintest.Press(t, model, "tab", "r", "tab", "r")

	shown := ansi.Strip(model.View())
	if !strings.Contains(shown, "item 001 appeared") || strings.Contains(shown, "cannot delete old events") {
		t.Fatalf("the events board shows %q, expected the new event and no repeated failure", shown)
	}

	clock = clock.Add(pruneRetryInterval + time.Minute)
	plugintest.Press(t, model, "r", "r")

	if shown := ansi.Strip(model.View()); !strings.Contains(shown, "cannot delete old events") {
		t.Fatalf("an hour after the failure the events board shows %q, expected the delete to be tried again", shown)
	}
}
