package plugin

import (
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
	model := modelFor(t, fakePlugin{name: "fake", setup: func(setupHost *Host) error {
		host = setupHost
		setupHost.AddBoard(groceryBoard(newRowSource(groceries()...)))
		setupHost.AddFeed(Feed{Name: "comments", Poll: source.poll})
		setupHost.Subscribe(recorder.receive)
		return nil
	}})
	return model, host, recorder
}

func ids(recorder *eventRecorder) []string {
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
	source := &feedSource{events: []Event{commentEvent("first")}}
	model, host, recorder := feedModel(t, source)
	plugintest.Settle(t, model, host.PollFeed("comments"))
	source.set(commentEvent("first"), commentEvent("second"))

	plugintest.Settle(t, model, host.PollFeed("comments"))
	plugintest.Settle(t, model, host.PollFeed("comments"))

	if got := ids(recorder); len(got) != 1 || got[0] != "second" {
		t.Fatalf("delivered = %v", got)
	}
	if recorder.batches[0][0].Time.IsZero() {
		t.Fatalf("the event has no time")
	}
}

func TestEventWithoutAnIDIsDeliveredByEveryPoll(t *testing.T) {
	source := &feedSource{events: []Event{{Kind: "ticked"}}}
	model, host, recorder := feedModel(t, source)

	plugintest.Settle(t, model, host.PollFeed("comments"))
	plugintest.Settle(t, model, host.PollFeed("comments"))
	plugintest.Settle(t, model, host.PollFeed("comments"))

	if got := recorder.kinds(); len(got) != 2 {
		t.Fatalf("kinds = %v", got)
	}
}

func TestPollFeedPollsAtOnceAndIgnoresAnUnknownName(t *testing.T) {
	source := &feedSource{}
	model, host, _ := feedModel(t, source)

	plugintest.Settle(t, model, host.PollFeed("comments"))

	if source.pollCount() != 1 {
		t.Fatalf("polls = %d", source.pollCount())
	}
	if host.PollFeed("no such feed") != nil {
		t.Fatalf("an unknown feed gave a command")
	}
}

func TestFailedPollIsSkippedAndALaterPollStillDelivers(t *testing.T) {
	source := &feedSource{events: []Event{commentEvent("first")}}
	model, host, recorder := feedModel(t, source)
	plugintest.Settle(t, model, host.PollFeed("comments"))
	source.set(commentEvent("first"), commentEvent("second"))
	source.fail(errorForTests)
	plugintest.Settle(t, model, host.PollFeed("comments"))
	if len(recorder.batches) != 0 {
		t.Fatalf("a failed poll delivered %v", recorder.batches)
	}
	source.fail(nil)

	plugintest.Settle(t, model, host.PollFeed("comments"))

	if got := ids(recorder); len(got) != 1 || got[0] != "second" {
		t.Fatalf("delivered = %v", got)
	}
}

func TestFeedRemembersOnlyTheMostRecentIDs(t *testing.T) {
	var seen seenEvents
	for index := 0; index < seenEventLimit+1; index++ {
		seen.add(strings.Repeat("x", index+1))
	}

	if !seen.add("x") {
		t.Fatalf("the oldest ID was still remembered")
	}
	if seen.add(strings.Repeat("x", seenEventLimit+1)) {
		t.Fatalf("the newest ID was forgotten")
	}
}

// startedFeedTimer is one feed timer the host asked for.
type startedFeedTimer struct {
	generation int
	delay      time.Duration
}

func TestFeedTimerPollsAtTheIntervalAndOnlyTheNewestTimerCounts(t *testing.T) {
	source := &feedSource{}
	var started []startedFeedTimer
	host, err := buildHost(t, "plugins = [\"fake\"]\nrefresh_interval = \"3m\"\n", fakePlugin{name: "fake", setup: func(setupHost *Host) error {
		setupHost.AddBoard(groceryBoard(newRowSource(groceries()...)))
		setupHost.AddFeed(Feed{Name: "default", Poll: source.poll})
		setupHost.AddFeed(Feed{Name: "quick", Poll: source.poll, Interval: time.Second})
		return nil
	}})
	if err != nil {
		t.Fatal(err)
	}
	model := host.Model()
	model.startFeedTimer = func(feed, generation int, delay time.Duration) tea.Cmd {
		if feed == 0 {
			started = append(started, startedFeedTimer{generation: generation, delay: delay})
		} else if delay != time.Second {
			t.Errorf("quick feed delay = %v", delay)
		}
		return nil
	}
	plugintest.Settle(t, model, host.PollFeed("default"))
	plugintest.Settle(t, model, host.PollFeed("default"))
	pollsBefore := source.pollCount()

	plugintest.Send(t, model, feedTickMessage{feed: 0, generation: started[0].generation})
	if source.pollCount() != pollsBefore {
		t.Fatalf("a replaced timer polled")
	}
	plugintest.Send(t, model, feedTickMessage{feed: 0, generation: started[1].generation})

	if source.pollCount() != pollsBefore+1 {
		t.Fatalf("the newest timer did not poll")
	}
	if started[0].delay != 3*time.Minute {
		t.Fatalf("delay = %v, expected the refresh interval", started[0].delay)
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
