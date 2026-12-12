package plugin

import (
	"slices"
	"time"

	tea "github.com/charmbracelet/bubbletea"
)

type Event struct {
	Board   string
	RowKey  string
	Kind    string
	Summary string
	Row     Row
	Detail  string
	ID      string
	Actor   string
	Time    time.Time
}

type eventHub struct {
	handlers []func(events []Event) tea.Cmd

	batches *inbox[[]Event]
}

func newEventHub() *eventHub {
	return &eventHub{batches: newInbox[[]Event]()}
}

type refreshBoardMessage struct{ board int }

type publishedMessage struct {
	batches [][]Event
}

func (host *Host) Subscribe(handler func(events []Event) tea.Cmd) {
	host.events.handlers = append(host.events.handlers, handler)
}

func (host *Host) Publish(events ...Event) {
	if len(events) == 0 || len(host.events.handlers) == 0 {
		return
	}
	events = stampTimes(slices.Clone(events), time.Now())
	host.events.batches.send(events)
}

func (host *Host) RefreshBoard(boardName string) tea.Cmd {
	index, found := host.boardIndex(boardName)
	if !found {
		return nil
	}
	return func() tea.Msg { return refreshBoardMessage{board: index} }
}

func stampTimes(events []Event, now time.Time) []Event {
	for index := range events {
		if events[index].Time.IsZero() {
			events[index].Time = now
		}
	}
	return events
}

func (m *Model) listenForEvents() tea.Cmd {
	hub := m.events
	return func() tea.Msg { return publishedMessage{batches: hub.batches.receive()} }
}

func (m *Model) deliverPublished(message publishedMessage) tea.Cmd {
	commands := []tea.Cmd{m.listenForEvents()}
	for _, batch := range message.batches {
		commands = append(commands, m.deliver(batch))
	}
	return tea.Batch(commands...)
}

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

func (board *boardState) changesOfRow(previous, current Row, now time.Time) []Event {
	if board.spec.Changes == nil || !board.baselined {
		return nil
	}
	return board.completed(board.spec.Changes(previous, current), now)
}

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

func (board *boardState) completed(events []Event, now time.Time) []Event {
	for index := range events {
		if events[index].Board == "" {
			events[index].Board = board.spec.Name
		}
	}
	return stampTimes(events, now)
}
