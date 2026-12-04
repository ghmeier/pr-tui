package events

import (
	"bytes"
	"flag"
	"fmt"
	"strings"
	"sync"
	"testing"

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

// eventsAfterLoads loads the reporter's board with each of the counts of items in turn and returns
// the lines that the events board prints.
func eventsAfterLoads(t *testing.T, counts ...int) []string {
	t.Helper()
	source := &reporter{}
	file := configtest.Load(t, "plugins = [\"reporter\", \"events\"]\n")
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

func TestEventsBoardListsTheNewestEventFirst(t *testing.T) {
	printed := eventsAfterLoads(t, 0, 2, 3)

	if len(printed) != 3 {
		t.Fatalf("lines = %v", printed)
	}
	for position, expected := range []string{"item 003", "item 002", "item 001"} {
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
	if !strings.Contains(printed[0], "item 600") || !strings.Contains(printed[len(printed)-1], "item 101") {
		t.Fatalf("first = %q, last = %q", printed[0], printed[len(printed)-1])
	}
}

func TestPublishedEventShowsOnTheEventsBoardWithoutWaitingForTheRefreshInterval(t *testing.T) {
	source := &reporter{}
	file := configtest.Load(t, "plugins = [\"reporter\", \"events\"]\n")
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
