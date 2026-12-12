package plugin

import (
	"slices"
	"time"

	tea "github.com/charmbracelet/bubbletea"
)

// Event is something that changed on a board, or that a plugin reports, such as a reply from a session.
type Event struct {
	// Board is the board's name, or the plugin's for an event that is not about a row.
	Board string
	// RowKey is empty when the event is not about a row.
	RowKey string
	// Kind is defined by the plugin that reports the event, such as "ci_failed".
	Kind string
	// Summary is one line for a person or an agent, such as "storefront #12: CI failed".
	Summary string
	// Row is the row the event is about as the board last had it, when the reporter has one. It lets a
	// subscriber on the update loop read a row that has left the board.
	Row Row
	// Detail is the full text when Summary shortens it, such as a whole reply.
	Detail string
	// ID identifies the event at its source, such as a comment's id. It only has to be unique among
	// the events of one Board. A Feed drops an event whose ID it delivered before, and the events
	// store keeps one event for each Board and ID; Publish and Board.Changes deliver what they are
	// given. Empty means the event is never treated as a repeat.
	ID string
	// Actor is who did it, or "" for a change in state that nobody in particular made.
	Actor string
	// Time is when the event happened, or was noticed when the reporter cannot tell. The host fills
	// it in when the reporter leaves it zero.
	Time time.Time
}

// eventHub carries events from any goroutine to the subscribers, which run on the update loop.
type eventHub struct {
	// handlers are only added while plugins are set up, before any model runs, so they need no lock.
	handlers []func(events []Event) tea.Cmd

	// batches holds the published events that no subscriber has seen yet, one batch for each call
	// to Publish.
	batches *inbox[[]Event]
}

func newEventHub() *eventHub {
	return &eventHub{batches: newInbox[[]Event]()}
}

// refreshBoardMessage asks the host to reload a board.
type refreshBoardMessage struct{ board int }

// publishedMessage carries the batches that were published since the model last listened.
type publishedMessage struct {
	batches [][]Event
}

// Subscribe calls the handler on the update loop with each batch of events, one batch per load or
// Publish. It must return quickly; slow work goes in the command it returns.
func (host *Host) Subscribe(handler func(events []Event) tea.Cmd) {
	host.events.handlers = append(host.events.handlers, handler)
}

// Publish sends events to the subscribers. It is safe from any goroutine.
func (host *Host) Publish(events ...Event) {
	// Nothing listens when no one subscribed, so a queued batch would never be taken.
	if len(events) == 0 || len(host.events.handlers) == 0 {
		return
	}
	events = stampTimes(slices.Clone(events), time.Now())
	host.events.batches.send(events)
}

// RefreshBoard reloads the named board, as its refresh key does. It returns nil for a name no board
// has. A subscriber returns it to show what an event changed.
func (host *Host) RefreshBoard(boardName string) tea.Cmd {
	index, found := host.boardIndex(boardName)
	if !found {
		return nil
	}
	return func() tea.Msg { return refreshBoardMessage{board: index} }
}

// stampTimes gives the events that have no time the given one.
func stampTimes(events []Event, now time.Time) []Event {
	for index := range events {
		if events[index].Time.IsZero() {
			events[index].Time = now
		}
	}
	return events
}

// listenForEvents waits until something is published and returns everything queued by then. The
// model starts a new one each time it handles the message, so exactly one is waiting.
func (m *Model) listenForEvents() tea.Cmd {
	hub := m.events
	return func() tea.Msg { return publishedMessage{batches: hub.batches.receive()} }
}

// deliverPublished hands each published batch to the subscribers and listens for the next.
func (m *Model) deliverPublished(message publishedMessage) tea.Cmd {
	commands := []tea.Cmd{m.listenForEvents()}
	for _, batch := range message.batches {
		commands = append(commands, m.deliver(batch))
	}
	return tea.Batch(commands...)
}

// deliver gives a batch to every subscriber. An empty batch is not delivered.
func (m *Model) deliver(events []Event) tea.Cmd {
	if len(events) == 0 {
		return nil
	}
	events = m.withRows(events)
	commands := make([]tea.Cmd, len(m.events.handlers))
	for index, handler := range m.events.handlers {
		commands[index] = handler(slices.Clone(events))
	}
	return tea.Batch(commands...)
}

// withRows gives each event that names a row of a board but carries none the board's current row,
// as a Changes event does, so that a subscriber can read what the reporter could not. An event
// whose row is not on the board stays without one.
func (m *Model) withRows(events []Event) []Event {
	events = slices.Clone(events)
	for index, event := range events {
		if event.Row != nil || event.Board == "" || event.RowKey == "" {
			continue
		}
		if boardIndex, found := m.boardIndexOf(event.Board); found {
			if row, found := m.boards[boardIndex].rowWithKey(event.RowKey); found {
				events[index].Row = row
			}
		}
	}
	return events
}

// changesOfLoad is what the board's Changes reports between the rows shown before a load and the
// rows it returned. The first load only sets the baseline, so it reports nothing.
func (board *boardState) changesOfLoad(previous, current []Row, now time.Time) []Event {
	if board.spec.Changes == nil || !board.baselined {
		return nil
	}
	previousByKey := make(map[string]Row, len(previous))
	for _, row := range previous {
		previousByKey[row.Key()] = row
	}
	currentKeys := make(map[string]bool, len(current))
	var events []Event
	for _, row := range current {
		currentKeys[row.Key()] = true
		events = append(events, board.spec.Changes(previousByKey[row.Key()], row)...)
	}
	for _, row := range previous {
		if !currentKeys[row.Key()] {
			events = append(events, board.spec.Changes(row, nil)...)
		}
	}
	return board.completed(events, now)
}

// changesOfRow is what the board's Changes reports for one row that was reloaded.
// Like a load, it reports nothing before the board has a baseline, because the row it replaces may
// have been restored from the last session.
func (board *boardState) changesOfRow(previous, current Row, now time.Time) []Event {
	if board.spec.Changes == nil || !board.baselined {
		return nil
	}
	return board.completed(board.spec.Changes(previous, current), now)
}

// storeColumnValues keeps the values a fetch delivered, unless those of a newer fetch are already kept, and
// returns what the column's Changes reports for the rows that had a value before. A row's first
// value only sets the baseline, and a value restored from the last session is not a value before.
func (board *boardState) storeColumnValues(message columnLoadedMessage, now time.Time) []Event {
	origins := board.dataOrigins[message.column]
	column := board.spec.Columns[message.column]
	keys := make([]string, 0, len(message.values))
	for key := range message.values {
		keys = append(keys, key)
	}
	slices.Sort(keys)
	var events []Event
	for _, key := range keys {
		if stored, found := origins[key]; found && message.origin.olderThan(stored) {
			continue
		}
		previous, hadPrevious := board.data[message.column][key]
		hadPrevious = hadPrevious && !board.restoredValues[message.column][key]
		current := message.values[key]
		board.data[message.column][key] = current
		origins[key] = message.origin
		delete(board.restoredValues[message.column], key)
		if !hadPrevious || column.Changes == nil {
			continue
		}
		if row, found := board.rowWithKey(key); found {
			events = append(events, column.Changes(row, previous, current)...)
		}
	}
	return board.completed(events, now)
}

// completed fills in what the board knows and its plugin may leave out: the board's name and the
// time.
func (board *boardState) completed(events []Event, now time.Time) []Event {
	for index := range events {
		if events[index].Board == "" {
			events[index].Board = board.spec.Name
		}
	}
	return stampTimes(events, now)
}
