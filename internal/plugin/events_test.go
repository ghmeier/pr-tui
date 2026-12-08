package plugin

import (
	"slices"
	"sync"
	"testing"

	tea "github.com/charmbracelet/bubbletea"

	"github.com/ghmeier/pr-tui/internal/plugin/plugintest"
)

// announceChanges reports a row that appeared, left, or differs from what it was, and is the
// Changes function of the fake boards.
func announceChanges(previous, current Row) []Event {
	switch {
	case previous == nil:
		return []Event{{RowKey: current.Key(), Kind: "added"}}
	case current == nil:
		return []Event{{RowKey: previous.Key(), Kind: "removed"}}
	case previous != current:
		return []Event{{RowKey: current.Key(), Kind: "changed"}}
	}
	return nil
}

// eventRecorder is a subscriber that keeps every batch it receives.
type eventRecorder struct {
	batches [][]Event
}

func (recorder *eventRecorder) receive(events []Event) tea.Cmd {
	recorder.batches = append(recorder.batches, events)
	return nil
}

func (recorder *eventRecorder) kinds() []string {
	var kinds []string
	for _, batch := range recorder.batches {
		for _, event := range batch {
			kinds = append(kinds, event.Kind)
		}
	}
	return kinds
}

// watchedModel is a loaded model of a board that reports changes, with the host that Publish
// belongs to and one recorder for each requested subscriber.
func watchedModel(t *testing.T, board Board, subscribers int) (*Model, *Host, []*eventRecorder) {
	t.Helper()
	board.Changes = announceChanges
	recorders := make([]*eventRecorder, subscribers)
	for index := range recorders {
		recorders[index] = &eventRecorder{}
	}
	var host *Host
	watcher := fakePlugin{name: "fake", setup: func(setupHost *Host) error {
		host = setupHost
		setupHost.AddBoard(board)
		for _, recorder := range recorders {
			setupHost.Subscribe(recorder.receive)
		}
		return nil
	}}
	model := modelFor(t, watcher)
	return model, host, recorders
}

func TestFirstLoadOfABoardReportsNoEvents(t *testing.T) {
	source := newRowSource(groceries()...)

	_, _, recorders := watchedModel(t, groceryBoard(source), 1)

	if len(recorders[0].batches) != 0 {
		t.Fatalf("batches = %v", recorders[0].batches)
	}
}

func TestLaterLoadReportsAddedRemovedAndChangedRowsInOneBatch(t *testing.T) {
	apple, broccoli, cherry := fruit("apple-key", "apple"), vegetable("broccoli-key", "broccoli"), fruit("cherry-key", "cherry")
	source := newRowSource(apple, broccoli, cherry)
	model, _, recorders := watchedModel(t, groceryBoard(source), 1)
	ripeCherry, date := fruit(cherry.key, "ripe cherry"), fruit("date-key", "date")
	source.set(broccoli, ripeCherry, date)

	plugintest.Press(t, model, "r")

	if len(recorders[0].batches) != 1 {
		t.Fatalf("batches = %v, expected one", recorders[0].batches)
	}
	var keys []string
	for _, event := range recorders[0].batches[0] {
		keys = append(keys, event.RowKey)
	}
	if expected := []string{ripeCherry.key, date.key, apple.key}; !slices.Equal(keys, expected) {
		t.Fatalf("row keys = %v, expected %v", keys, expected)
	}
	if expected := []string{"changed", "added", "removed"}; !slices.Equal(recorders[0].kinds(), expected) {
		t.Fatalf("kinds = %v, expected %v", recorders[0].kinds(), expected)
	}
}

func TestEventsReportedByABoardCarryItsNameAndATime(t *testing.T) {
	source := newRowSource(groceries()...)
	model, _, recorders := watchedModel(t, groceryBoard(source), 1)
	source.set()

	plugintest.Press(t, model, "r")

	event := recorders[0].batches[0][0]
	if event.Board != groceryBoard(source).Name || event.Time.IsZero() {
		t.Fatalf("event = %+v", event)
	}
}

func TestLoadOfUnchangedRowsReportsNoEvents(t *testing.T) {
	source := newRowSource(groceries()...)
	model, _, recorders := watchedModel(t, groceryBoard(source), 1)

	plugintest.Press(t, model, "r")

	if len(recorders[0].batches) != 0 {
		t.Fatalf("batches = %v", recorders[0].batches)
	}
}

func TestRowRefreshComparesOnlyThatRow(t *testing.T) {
	rows := groceries()
	source := newRowSource(rows...)
	renamed := fruit(rows[0].Key(), "green apple")
	board := boardRefreshingRow(source, &reloader{current: map[string]Row{renamed.key: renamed}}, succeeds)
	model, _, recorders := watchedModel(t, board, 1)
	source.set(vegetable(rows[1].Key(), "purple broccoli"))

	plugintest.Press(t, model, "x")

	if len(recorders[0].batches) != 1 || len(recorders[0].batches[0]) != 1 || recorders[0].batches[0][0].RowKey != renamed.key {
		t.Fatalf("batches = %v, expected one event about %s", recorders[0].batches, renamed.key)
	}
}

func TestRowRefreshOfARowThatLeftReportsItAsRemoved(t *testing.T) {
	rows := groceries()
	source := newRowSource(rows...)
	board := boardRefreshingRow(source, &reloader{current: map[string]Row{}}, succeeds)
	model, _, recorders := watchedModel(t, board, 1)

	plugintest.Press(t, model, "x")

	if expected := []string{"removed"}; !slices.Equal(recorders[0].kinds(), expected) {
		t.Fatalf("kinds = %v, expected %v", recorders[0].kinds(), expected)
	}
}

func TestFailedLoadReportsNothingAndKeepsTheRowsItComparesLaterLoadsWith(t *testing.T) {
	rows := groceries()
	source := newRowSource(rows...)
	model, _, recorders := watchedModel(t, groceryBoard(source), 1)
	source.fail(errorForTests)

	plugintest.Press(t, model, "r")

	if len(recorders[0].batches) != 0 {
		t.Fatalf("batches after a failed load = %v", recorders[0].batches)
	}
	source.fail(nil)
	source.set(rows[1], rows[2])
	plugintest.Press(t, model, "r")
	if expected := []string{"removed"}; !slices.Equal(recorders[0].kinds(), expected) {
		t.Fatalf("kinds = %v, expected %v", recorders[0].kinds(), expected)
	}
}

func TestPublishFromAnotherGoroutineReachesSubscribersOnlyWhenTheModelUpdates(t *testing.T) {
	model, host, recorders := watchedModel(t, groceryBoard(newRowSource(groceries()...)), 1)
	published := Event{Board: "sessions", Kind: "replied", Summary: "a session replied"}
	waiting := make(chan tea.Msg)
	go func() { waiting <- model.listenForEvents()() }()

	go host.Publish(published)
	message := <-waiting

	if len(recorders[0].batches) != 0 {
		t.Fatalf("a subscriber ran before the model updated: %v", recorders[0].batches)
	}
	model.update(message)
	received := recorders[0].batches[0][0]
	if received.Kind != published.Kind || received.Summary != published.Summary || received.Time.IsZero() {
		t.Fatalf("received = %+v, published %+v", received, published)
	}
}

func TestEveryPublishIsItsOwnBatch(t *testing.T) {
	model, host, recorders := watchedModel(t, groceryBoard(newRowSource(groceries()...)), 1)
	host.Publish(Event{Kind: "first"}, Event{Kind: "second"})
	host.Publish(Event{Kind: "third"})

	model.update(model.listenForEvents()())

	if len(recorders[0].batches) != 2 || len(recorders[0].batches[0]) != 2 || len(recorders[0].batches[1]) != 1 {
		t.Fatalf("batches = %v", recorders[0].batches)
	}
}

func TestEverySubscriberReceivesTheBatch(t *testing.T) {
	source := newRowSource(groceries()...)
	model, _, recorders := watchedModel(t, groceryBoard(source), 2)
	source.set()

	plugintest.Press(t, model, "r")

	for index, recorder := range recorders {
		if len(recorder.kinds()) != len(groceries()) {
			t.Fatalf("subscriber %d received %v", index, recorder.kinds())
		}
	}
}

// stockLevels is where the fake stock column's fetch reads its values from.
type stockLevels struct {
	mutex  sync.Mutex
	values map[string]any
}

func (levels *stockLevels) set(values map[string]any) {
	levels.mutex.Lock()
	defer levels.mutex.Unlock()
	levels.values = values
}

func (levels *stockLevels) load([]Row) []Fetch {
	return []Fetch{func() (map[string]any, error) {
		levels.mutex.Lock()
		defer levels.mutex.Unlock()
		return levels.values, nil
	}}
}

// restockedModel is a loaded model of a grocery board whose stock column reports a change of value
// as an event.
func restockedModel(t *testing.T, levels *stockLevels) (*Model, *eventRecorder) {
	t.Helper()
	board := groceryBoard(newRowSource(groceries()...))
	column := stockColumn(levels.load)
	column.Changes = func(row Row, previous, current any) []Event {
		if previous == current {
			return nil
		}
		return []Event{{RowKey: row.Key(), Kind: "restocked", Summary: previous.(string) + " to " + current.(string)}}
	}
	board.Columns = append(board.Columns, column)
	model, _, recorders := watchedModel(t, board, 1)
	return model, recorders[0]
}

func TestFirstValueOfAColumnReportsNoEvent(t *testing.T) {
	levels := &stockLevels{}
	levels.set(map[string]any{"apple-key": "3"})

	_, recorder := restockedModel(t, levels)

	if len(recorder.batches) != 0 {
		t.Fatalf("batches = %v", recorder.batches)
	}
}

func TestChangedValueOfAColumnReportsTheColumnsEventsInOneBatch(t *testing.T) {
	levels := &stockLevels{}
	levels.set(map[string]any{"apple-key": "3", "cherry-key": "9"})
	model, recorder := restockedModel(t, levels)
	levels.set(map[string]any{"apple-key": "0", "cherry-key": "4"})

	plugintest.Press(t, model, "r")

	if len(recorder.batches) != 1 || len(recorder.batches[0]) != 2 {
		t.Fatalf("batches = %v", recorder.batches)
	}
	first := recorder.batches[0][0]
	if first.RowKey != "apple-key" || first.Summary != "3 to 0" || first.Board != "groceries" || first.Time.IsZero() {
		t.Fatalf("event = %+v", first)
	}
}

func TestEqualValueOfAColumnReportsNoEvent(t *testing.T) {
	levels := &stockLevels{}
	levels.set(map[string]any{"apple-key": "3"})
	model, recorder := restockedModel(t, levels)

	plugintest.Press(t, model, "r")

	if len(recorder.batches) != 0 {
		t.Fatalf("batches = %v", recorder.batches)
	}
}

func TestRefreshBoardReloadsTheNamedBoardAndIgnoresAnUnknownName(t *testing.T) {
	source := newRowSource(groceries()...)
	model, host, _ := watchedModel(t, groceryBoard(source), 0)
	loadsBefore := source.loadCount()

	plugintest.Settle(t, model, host.RefreshBoard("groceries"))

	if source.loadCount() != loadsBefore+1 {
		t.Fatalf("loads = %d, expected %d", source.loadCount(), loadsBefore+1)
	}
	if host.RefreshBoard("no such board") != nil {
		t.Fatalf("an unknown board gave a command")
	}
}

func TestPublishWithoutSubscribersQueuesNothing(t *testing.T) {
	var host *Host
	modelFor(t, fakePlugin{name: "fake", setup: func(setupHost *Host) error {
		host = setupHost
		setupHost.AddBoard(groceryBoard(newRowSource(groceries()...)))
		return nil
	}})

	host.Publish(Event{Kind: "ignored"})

	if queued := len(host.events.batches.queue); queued != 0 {
		t.Fatalf("queued batches = %d", queued)
	}
}
