package plugin

import (
	"fmt"
	"slices"
	"strings"
	"sync"
	"testing"
	"time"

	tea "github.com/charmbracelet/bubbletea"

	"github.com/ghmeier/pr-tui/internal/plugin/plugintest"
)

// feedSource is where a fake feed's events come from. A test changes them between polls.
type feedSource struct {
	mutex  sync.Mutex
	events []Event
	err    error
	polls  int
}

func (source *feedSource) set(events ...Event) {
	source.mutex.Lock()
	defer source.mutex.Unlock()
	source.events = events
}

func (source *feedSource) fail(err error) {
	source.mutex.Lock()
	defer source.mutex.Unlock()
	source.err = err
}

func (source *feedSource) pollCount() int {
	source.mutex.Lock()
	defer source.mutex.Unlock()
	return source.polls
}

func (source *feedSource) poll() ([]Event, error) {
	source.mutex.Lock()
	defer source.mutex.Unlock()
	source.polls++
	return source.events, source.err
}

func commentEvent(id string) Event { return Event{ID: id, Kind: "commented", Actor: "reviewer"} }

// feedModel is a model with one feed of the source and a recorder subscribed to the events.
func feedModel(t *testing.T, source *feedSource) (*Model, *Host, *eventRecorder) {
	t.Helper()
	recorder := &eventRecorder{}
	var host *Host
	model := modelFor(t, feedPlugin(source, recorder, &host))
	return model, host, recorder
}

// feedPlugin sets up a board, the feed of the source, and a subscription of the recorder, and
// hands the host to the caller.
func feedPlugin(source *feedSource, recorder *eventRecorder, host **Host) fakePlugin {
	return fakePlugin{name: "fake", setup: func(setupHost *Host) error {
		*host = setupHost
		setupHost.AddBoard(groceryBoard(newRowSource(groceries()...)))
		setupHost.AddFeed(Feed{Name: "comments", Poll: source.poll})
		setupHost.Subscribe(recorder.receive)
		return nil
	}}
}

func deliveredIDs(recorder *eventRecorder) []string {
	var ids []string
	for _, batch := range recorder.batches {
		for _, event := range batch {
			ids = append(ids, event.ID)
		}
	}
	return ids
}

func TestFirstPollOfAFeedDeliversNothing(t *testing.T) {
	source := &feedSource{events: []Event{commentEvent("first"), commentEvent("second")}}
	model, host, recorder := feedModel(t, source)

	plugintest.Settle(t, model, host.PollFeed("comments"))

	if len(recorder.batches) != 0 {
		t.Fatalf("batches = %v", recorder.batches)
	}
}

func TestLaterPollDeliversOnlyEventsWithANewID(t *testing.T) {
	known, added := commentEvent("first"), commentEvent("second")
	source := &feedSource{events: []Event{known}}
	model, host, recorder := feedModel(t, source)
	plugintest.Settle(t, model, host.PollFeed("comments"))
	source.set(known, added)

	plugintest.Settle(t, model, host.PollFeed("comments"))
	plugintest.Settle(t, model, host.PollFeed("comments"))

	if got := deliveredIDs(recorder); len(got) != 1 || got[0] != added.ID {
		t.Fatalf("delivered = %v, expected only %q", got, added.ID)
	}
}

func TestFeedStampsTheTimeOfADeliveredEventThatHasNone(t *testing.T) {
	source := &feedSource{}
	model, host, recorder := feedModel(t, source)
	plugintest.Settle(t, model, host.PollFeed("comments"))
	source.set(commentEvent("first"))

	plugintest.Settle(t, model, host.PollFeed("comments"))

	if len(recorder.batches) != 1 || recorder.batches[0][0].Time.IsZero() {
		t.Fatalf("batches = %+v", recorder.batches)
	}
}

func TestEventWithoutAnIDIsDeliveredByEveryPollAfterTheFirst(t *testing.T) {
	source := &feedSource{events: []Event{{Kind: "ticked"}}}
	model, host, recorder := feedModel(t, source)

	plugintest.Settle(t, model, host.PollFeed("comments"))
	plugintest.Settle(t, model, host.PollFeed("comments"))
	plugintest.Settle(t, model, host.PollFeed("comments"))

	if got := recorder.kinds(); len(got) != 2 {
		t.Fatalf("kinds = %v", got)
	}
}

func TestPollFeedPollsTheNamedFeedAtOnce(t *testing.T) {
	source := &feedSource{}
	model, host, _ := feedModel(t, source)

	plugintest.Settle(t, model, host.PollFeed("comments"))

	if source.pollCount() != 1 {
		t.Fatalf("polls = %d", source.pollCount())
	}
}

func TestPollFeedGivesNoCommandForAnUnknownName(t *testing.T) {
	_, host, _ := feedModel(t, &feedSource{})

	if command := host.PollFeed("no such feed"); command != nil {
		t.Fatalf("an unknown feed gave a command")
	}
}

func TestFailedPollIsSkippedAndALaterPollStillDelivers(t *testing.T) {
	known, added := commentEvent("first"), commentEvent("second")
	source := &feedSource{events: []Event{known}}
	model, host, recorder := feedModel(t, source)
	plugintest.Settle(t, model, host.PollFeed("comments"))
	source.set()
	source.fail(errorForTests)
	plugintest.Settle(t, model, host.PollFeed("comments"))
	source.set(known, added)
	source.fail(nil)

	plugintest.Settle(t, model, host.PollFeed("comments"))

	if got := deliveredIDs(recorder); len(got) != 1 || got[0] != added.ID {
		t.Fatalf("delivered = %v, expected only %q", got, added.ID)
	}
}

func TestFeedDeliversNothingTwiceWhenAPollListsMoreEventsThanItRemembersAtLeast(t *testing.T) {
	var listed []Event
	for index := 0; index < seenEventLimit+500; index++ {
		listed = append(listed, commentEvent(fmt.Sprint(index)))
	}
	source := &feedSource{events: listed}
	model, host, recorder := feedModel(t, source)
	plugintest.Settle(t, model, host.PollFeed("comments"))

	plugintest.Settle(t, model, host.PollFeed("comments"))

	if len(recorder.batches) != 0 {
		t.Fatalf("a repeated poll delivered %d events", len(deliveredIDs(recorder)))
	}
}

func TestFeedDropsNewEventsThatHappenedBeforeTheFirstPollStarted(t *testing.T) {
	started := time.Date(2026, 1, 2, 9, 0, 0, 0, time.UTC)
	source := &feedSource{}
	model, host, recorder := feedModel(t, source)
	model.now = func() time.Time { return started }
	plugintest.Settle(t, model, host.PollFeed("comments"))
	old := Event{ID: "old", Time: started.Add(-time.Hour)}
	skewed := Event{ID: "skewed", Time: started.Add(-startMargin / 2)}
	later := Event{ID: "later", Time: started.Add(time.Minute)}
	source.set(old, skewed, later)

	plugintest.Settle(t, model, host.PollFeed("comments"))

	if got := deliveredIDs(recorder); !slices.Equal(got, []string{skewed.ID, later.ID}) {
		t.Fatalf("delivered = %v, expected %q and %q", got, skewed.ID, later.ID)
	}
}

func TestFeedPollAskedForWhileOneRunsStartsExactlyOneMoreWhenItFinishes(t *testing.T) {
	source := &feedSource{}
	model, host, _ := feedModel(t, source)
	_, running := model.Update(host.PollFeed("comments")())
	if running == nil {
		t.Fatalf("the first request started no poll")
	}

	_, second := model.Update(host.PollFeed("comments")())
	_, third := model.Update(feedTickMessage{feed: 0, generation: model.feeds[0].timers.newest})
	pollsWhileRunning := source.pollCount()
	_, followUp := model.Update(running())

	if second != nil || third != nil || pollsWhileRunning != 0 {
		t.Fatalf("a poll was started while one ran")
	}
	if followUp == nil {
		t.Fatalf("no poll followed the one that ran")
	}
	model.Update(followUp())
	if source.pollCount() != 2 {
		t.Fatalf("polls = %d, expected 2", source.pollCount())
	}
}

func TestFeedEventThatNamesARowOfABoardCarriesItsCurrentRow(t *testing.T) {
	rows := groceries()
	named := Event{ID: "on a row", Board: "groceries", RowKey: rows[0].Key()}
	elsewhere := Event{ID: "gone", Board: "groceries", RowKey: "no-such-key"}
	source := &feedSource{}
	model, host, recorder := feedModel(t, source)
	plugintest.Settle(t, model, host.PollFeed("comments"))
	source.set(named, elsewhere)

	plugintest.Settle(t, model, host.PollFeed("comments"))

	delivered := recorder.batches[0]
	if delivered[0].Row == nil || delivered[0].Row.Key() != rows[0].Key() {
		t.Fatalf("row = %v, expected the row %q", delivered[0].Row, rows[0].Key())
	}
	if delivered[1].Row != nil {
		t.Fatalf("an event about a missing row got %v", delivered[1].Row)
	}
}

// timedFeeds is a model with a default feed and a quick one, whose timers the test watches. The
// refresh interval is three minutes.
type timedFeeds struct {
	model   *Model
	host    *Host
	source  *feedSource
	started map[int][]startedFeedTimer
}

// startedFeedTimer is one feed timer the host asked for.
type startedFeedTimer struct {
	generation int
	delay      time.Duration
}

const quickFeedInterval = time.Second

func newTimedFeeds(t *testing.T) *timedFeeds {
	t.Helper()
	feeds := &timedFeeds{source: &feedSource{}, started: map[int][]startedFeedTimer{}}
	host, err := buildHost(t, "plugins = [\"fake\"]\nrefresh_interval = \"3m\"\n", fakePlugin{name: "fake", setup: func(setupHost *Host) error {
		setupHost.AddBoard(groceryBoard(newRowSource(groceries()...)))
		setupHost.AddFeed(Feed{Name: "default", Poll: feeds.source.poll})
		setupHost.AddFeed(Feed{Name: "quick", Poll: feeds.source.poll, Interval: quickFeedInterval})
		return nil
	}})
	if err != nil {
		t.Fatal(err)
	}
	feeds.host, feeds.model = host, host.Model()
	feeds.model.startFeedTimer = func(feed, generation int, delay time.Duration) tea.Cmd {
		feeds.started[feed] = append(feeds.started[feed], startedFeedTimer{generation: generation, delay: delay})
		return nil
	}
	return feeds
}

func TestFeedTimerWaitsTheRefreshIntervalWhenTheFeedHasNone(t *testing.T) {
	feeds := newTimedFeeds(t)

	plugintest.Settle(t, feeds.model, feeds.host.PollFeed("default"))

	if got := feeds.started[0]; len(got) != 1 || got[0].delay != feeds.model.refreshInterval {
		t.Fatalf("timers = %+v, expected one of %v", got, feeds.model.refreshInterval)
	}
}

func TestFeedTimerWaitsTheFeedsOwnInterval(t *testing.T) {
	feeds := newTimedFeeds(t)

	plugintest.Settle(t, feeds.model, feeds.host.PollFeed("quick"))

	if got := feeds.started[1]; len(got) != 1 || got[0].delay != quickFeedInterval {
		t.Fatalf("timers = %+v, expected one of %v", got, quickFeedInterval)
	}
}

func TestFeedTimerThatHasBeenReplacedDoesNotPoll(t *testing.T) {
	feeds := newTimedFeeds(t)
	plugintest.Settle(t, feeds.model, feeds.host.PollFeed("default"))
	plugintest.Settle(t, feeds.model, feeds.host.PollFeed("default"))
	pollsBefore := feeds.source.pollCount()

	plugintest.Send(t, feeds.model, feedTickMessage{feed: 0, generation: feeds.started[0][0].generation})

	if feeds.source.pollCount() != pollsBefore {
		t.Fatalf("a replaced timer polled")
	}
}

func TestNewestFeedTimerPolls(t *testing.T) {
	feeds := newTimedFeeds(t)
	plugintest.Settle(t, feeds.model, feeds.host.PollFeed("default"))
	plugintest.Settle(t, feeds.model, feeds.host.PollFeed("default"))
	pollsBefore := feeds.source.pollCount()

	plugintest.Send(t, feeds.model, feedTickMessage{feed: 0, generation: feeds.started[0][1].generation})

	if feeds.source.pollCount() != pollsBefore+1 {
		t.Fatalf("the newest timer did not poll")
	}
}

func TestSetupRejectsAFeedThatCannotRun(t *testing.T) {
	poll := func() ([]Event, error) { return nil, nil }
	tests := map[string][]Feed{
		"without a name":     {{Poll: poll}},
		"without a Poll":     {{Name: "comments"}},
		"negative Interval":  {{Name: "comments", Poll: poll, Interval: -time.Second}},
		"named like another": {{Name: "comments", Poll: poll}, {Name: "comments", Poll: poll}},
	}
	for name, feeds := range tests {
		t.Run(name, func(t *testing.T) {
			_, err := buildHost(t, "plugins = [\"fake\"]\n", fakePlugin{name: "fake", setup: func(host *Host) error {
				for _, feed := range feeds {
					host.AddFeed(feed)
				}
				return nil
			}})

			if err == nil || !strings.Contains(err.Error(), "fake") {
				t.Fatalf("err = %v, expected one that names the plugin", err)
			}
		})
	}
}

func TestFeedPollThatReturnsEventsAndAnErrorDeliversTheEventsAndShowsTheErrorOnTheOwnersBoard(t *testing.T) {
	known, added := commentEvent("first"), commentEvent("second")
	source := &feedSource{events: []Event{known}}
	model, host, recorder := feedModel(t, source)
	plugintest.Settle(t, model, host.PollFeed("comments"))
	source.set(known, added)
	source.fail(errorWithTwoLines)

	plugintest.Settle(t, model, host.PollFeed("comments"))

	if got := deliveredIDs(recorder); !slices.Equal(got, []string{added.ID}) {
		t.Fatalf("delivered = %v, expected only %q", got, added.ID)
	}
	if expected := "Events failed: first line"; !strings.Contains(statusLine(model), expected) {
		t.Fatalf("status = %q, expected %q", statusLine(model), expected)
	}
}

func TestFeedPollThatFailsWithoutEventsDoesNotBecomeTheBaseline(t *testing.T) {
	existing := commentEvent("existing")
	source := &feedSource{err: errorForTests}
	model, host, recorder := feedModel(t, source)
	plugintest.Settle(t, model, host.PollFeed("comments"))
	source.set(existing)
	source.fail(nil)

	plugintest.Settle(t, model, host.PollFeed("comments"))

	if len(recorder.batches) != 0 {
		t.Fatalf("delivered = %v, expected the first successful poll to be the baseline", deliveredIDs(recorder))
	}
}

func TestFeedFailureKeepsTheNoticeOfACommandThatIsStillRunning(t *testing.T) {
	source := &feedSource{err: errorForTests}
	var host *Host
	board := boardWithEffect(func(fakeRow) Effect {
		return Effect{Notice: "Merging…", Command: func() error { return nil }}
	})
	model := modelFor(t, fakePlugin{name: "fake", setup: func(setupHost *Host) error {
		host = setupHost
		setupHost.AddBoard(board)
		setupHost.AddFeed(Feed{Name: "comments", Poll: source.poll})
		return nil
	}})
	model.Update(plugintest.KeyMessage("x"))

	plugintest.Settle(t, model, host.PollFeed("comments"))

	if expected := "Merging…"; !strings.Contains(statusLine(model), expected) {
		t.Fatalf("status = %q, expected %q", statusLine(model), expected)
	}
}
