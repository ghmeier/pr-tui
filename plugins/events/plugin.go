package events

import (
	"flag"
	"fmt"
	"sync"
	"time"

	tea "github.com/charmbracelet/bubbletea"

	"github.com/ghmeier/pr-tui/internal/plugin"
)

const pluginName = "events"

const BoardName = pluginName

const capacity = 500

func init() {
	plugin.Register(&eventsPlugin{})
}

type eventsPlugin struct {
	now func() time.Time
}

func (*eventsPlugin) Name() string { return pluginName }

func (*eventsPlugin) Description() string {
	return "a board and searchable history of the events that other boards report; needs nothing more."
}

func (*eventsPlugin) Flags(*flag.FlagSet) {}

func (owner *eventsPlugin) Setup(host *plugin.Host) error {
	loaded, err := loadSettings(host.Section, host.ResolvePath)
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
			rows := make([]plugin.Row, len(stored))
			for index, row := range stored {
				rows[len(stored)-1-index] = row
			}
			return rows, nil
		},
		Columns: []plugin.Column{
			plugin.TextColumn("Time", 0, false, func(row plugin.Row) string { return row.(eventRow).Time.Local().Format("15:04:05") }),
			plugin.TextColumn("Board", 0, false, func(row plugin.Row) string { return row.(eventRow).Board }),
			plugin.TextColumn("Summary", 0, true, func(row plugin.Row) string { return row.(eventRow).Summary }),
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

func (recording *recordingFailure) take() error {
	recording.mutex.Lock()
	defer recording.mutex.Unlock()
	failure := recording.failure
	recording.failure = nil
	return failure
}
