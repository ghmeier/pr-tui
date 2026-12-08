// Package events is a board of the most recent events that other boards and plugins report, read
// like a log with the newest at the bottom, and a history of them on disk that agents can search. It
// is registered when imported, and only runs when "events" is in the plugins list of the
// configuration file. Its [events] table says where the history is kept and for how long.
package events

import (
	"flag"
	"fmt"
	"sync"
	"time"

	tea "github.com/charmbracelet/bubbletea"

	"github.com/ghmeier/pr-tui/internal/plugin"
	"github.com/ghmeier/pr-tui/internal/ui"
)

const pluginName = "events"

// BoardName is the name of the board, for plugins that add to it.
const BoardName = pluginName

// capacity is how many events the board shows; the oldest are left out first.
const capacity = 500

func init() {
	plugin.Register(&eventsPlugin{})
}

type eventsPlugin struct {
	// now is the clock for deciding when to delete old events; tests replace it.
	now func() time.Time
}

func (*eventsPlugin) Name() string { return pluginName }

func (*eventsPlugin) Description() string {
	return "a board and searchable history of the events that other boards report; needs nothing more."
}

// Flags has nothing to register, because this plugin takes no command-line flags.
func (*eventsPlugin) Flags(*flag.FlagSet) {}

func (owner *eventsPlugin) Setup(host *plugin.Host) error {
	loaded, err := loadSettings(host.Section, host.ConfigDirectory())
	if err != nil {
		return err
	}
	now := owner.now
	if now == nil {
		now = time.Now
	}
	recording := &recordingFailure{}
	history := &lazyStore{path: loaded.databasePath, keepDays: loaded.keepDays, now: now, pruneFailed: recording.remember}
	host.Subscribe(func(events []plugin.Event) tea.Cmd {
		refresh := host.RefreshBoard(BoardName)
		return func() tea.Msg {
			recording.remember(recordEvents(history, events))
			if refresh == nil {
				return nil
			}
			return refresh()
		}
	})
	host.AddTool(searchTool(history))
	host.AddBoard(plugin.Board{
		Name:    BoardName,
		Title:   "Events",
		Tail:    true,
		RowNoun: "events",
		Load: func() ([]plugin.Row, error) {
			if err := recording.take(); err != nil {
				return nil, err
			}
			opened, err := history.use()
			if err != nil {
				return nil, err
			}
			stored, err := opened.latest(capacity)
			if err != nil {
				return nil, fmt.Errorf("cannot read events from %s: %w", loaded.databasePath, err)
			}
			// The history lists the newest first, and a tail board wants the oldest first.
			rows := make([]plugin.Row, len(stored))
			for index, row := range stored {
				rows[len(stored)-1-index] = row
			}
			return rows, nil
		},
		Columns: []plugin.Column{
			{Header: "Time", Cell: func(row plugin.Row, _ any) []ui.Segment {
				return ui.PlainSegments(row.(eventRow).Time.Local().Format("15:04:05"))
			}},
			{Header: "Board", Cell: func(row plugin.Row, _ any) []ui.Segment {
				return ui.PlainSegments(row.(eventRow).Board)
			}},
			{Header: "Summary", Flexible: true, Cell: func(row plugin.Row, _ any) []ui.Segment {
				return ui.PlainSegments(row.(eventRow).Summary)
			}},
		},
	})
	return nil
}

func recordEvents(history *lazyStore, events []plugin.Event) error {
	opened, err := history.use()
	if err != nil {
		return fmt.Errorf("cannot save events: %w", err)
	}
	if err := opened.record(events); err != nil {
		return fmt.Errorf("cannot save events: %w", err)
	}
	return nil
}

// recordingFailure holds the last failure of background work on the history, such as saving events
// or deleting old ones, until the board loads next, which shows it. That work runs on background
// goroutines and the board loads on another, so it holds a lock.
type recordingFailure struct {
	mutex   sync.Mutex
	failure error
}

func (recording *recordingFailure) remember(err error) {
	recording.mutex.Lock()
	defer recording.mutex.Unlock()
	if err != nil {
		recording.failure = err
	}
}

// take returns the failure once, so the load after it shows the events again.
func (recording *recordingFailure) take() error {
	recording.mutex.Lock()
	defer recording.mutex.Unlock()
	failure := recording.failure
	recording.failure = nil
	return failure
}
