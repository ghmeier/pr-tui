// Package events is a board of the most recent events that other boards and plugins report, newest
// first. It is registered when imported, and only runs when "events" is in the plugins list of the
// configuration file. It has no configuration table.
package events

import (
	"flag"
	"strconv"
	"sync"
	"time"

	tea "github.com/charmbracelet/bubbletea"

	"github.com/ghmeier/pr-tui/internal/plugin"
	"github.com/ghmeier/pr-tui/internal/ui"
)

const pluginName = "events"

// BoardName is the name of the board, for plugins that add to it.
const BoardName = pluginName

// capacity is how many events the board keeps; the oldest are dropped first.
const capacity = 500

// refreshInterval is how often the board looks for events that arrived. Reading the list is cheap,
// and the host has no way for a plugin to ask a board to reload when something arrives.
const refreshInterval = time.Second

func init() {
	plugin.Register(&eventsPlugin{})
}

type eventsPlugin struct{}

func (*eventsPlugin) Name() string { return pluginName }

// Flags has nothing to register, because this plugin takes no command-line flags.
func (*eventsPlugin) Flags(*flag.FlagSet) {}

func (*eventsPlugin) Setup(host *plugin.Host) error {
	log := &eventLog{}
	host.Subscribe(log.record)
	host.AddBoard(plugin.Board{
		Name:            BoardName,
		Title:           "Events",
		RowNoun:         "events",
		RefreshInterval: refreshInterval,
		Load:            log.load,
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

// eventRow is an event as a row of the board. The sequence number makes its key unique, because
// two events can be about the same row at the same moment.
type eventRow struct {
	plugin.Event
	sequence int
}

func (row eventRow) Key() string { return strconv.Itoa(row.sequence) }

// eventLog keeps the latest events. Subscribers run on the update loop and the board loads on a
// background goroutine, so it holds a lock.
type eventLog struct {
	mutex sync.Mutex
	// newest is the sequence number of the most recent event, which is 0 before any.
	newest int
	// latest are the kept events, newest first.
	latest []plugin.Row
}

func (log *eventLog) record(events []plugin.Event) tea.Cmd {
	log.mutex.Lock()
	defer log.mutex.Unlock()
	added := make([]plugin.Row, 0, len(events))
	for _, event := range events {
		log.newest++
		added = append([]plugin.Row{eventRow{Event: event, sequence: log.newest}}, added...)
	}
	latest := append(added, log.latest...)
	log.latest = latest[:min(len(latest), capacity)]
	return nil
}

// load returns the kept events. The slice is never changed after it is handed out, so the board
// can read it while newer events arrive.
func (log *eventLog) load() ([]plugin.Row, error) {
	log.mutex.Lock()
	defer log.mutex.Unlock()
	return log.latest, nil
}
