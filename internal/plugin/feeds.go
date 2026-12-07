package plugin

import (
	"slices"
	"time"

	tea "github.com/charmbracelet/bubbletea"
)

// seenEventLimit is how many event IDs a feed remembers. A source lists only its recent events,
// so the oldest IDs can be forgotten without delivering anything twice.
const seenEventLimit = 5000

type pendingFeed struct {
	plugin string
	feed   Feed
}

// AddFeed registers a source of events. The host calls its Poll on a background goroutine once
// the program starts, and then every Interval after each poll finishes. The first poll only
// records which events the source already lists, so the events that existed before the program
// started are not delivered; every later poll delivers the events whose ID it has not seen. Call
// it from Setup. A feed without a Name or a Poll, with a negative Interval, or with the name of
// another feed is an error when the host starts.
func (host *Host) AddFeed(feed Feed) {
	host.feeds = append(host.feeds, pendingFeed{plugin: host.current, feed: feed})
}

// PollFeed returns a command that polls the named feed now instead of waiting for its timer, as
// an action does when its result will show up in the feed. Return it as Effect.After, so that it
// runs once the action's command has succeeded. It returns nil for a name no feed has. The poll
// delivers events like any other, except that a poll that is the feed's first only records them.
func (host *Host) PollFeed(name string) tea.Cmd {
	index := slices.IndexFunc(host.feeds, func(added pendingFeed) bool { return added.feed.Name == name })
	if index < 0 {
		return nil
	}
	return func() tea.Msg { return pollFeedMessage{feed: index} }
}

// pollFeedMessage asks the model to poll a feed now.
type pollFeedMessage struct{ feed int }

// feedPolledMessage is what a poll returned.
type feedPolledMessage struct {
	feed   int
	events []Event
	err    error
}

// feedTickMessage is the timer of one feed going off. It is ignored when the feed has started a
// newer timer since.
type feedTickMessage struct {
	feed       int
	generation int
}

// feedState is what the model keeps for a feed. It is only used on the update loop.
type feedState struct {
	spec      Feed
	seen      seenEvents
	baselined bool
	timers    timerSeries
}

// seenEvents is the most recent event IDs a feed has returned, oldest first.
type seenEvents struct {
	order []string
	set   map[string]bool
}

// add records the ID and reports whether it was new.
func (seen *seenEvents) add(id string) bool {
	if seen.set[id] {
		return false
	}
	if seen.set == nil {
		seen.set = map[string]bool{}
	}
	seen.set[id] = true
	seen.order = append(seen.order, id)
	if len(seen.order) > seenEventLimit {
		delete(seen.set, seen.order[0])
		seen.order = seen.order[1:]
	}
	return true
}

func startFeedTimer(feed, generation int, delay time.Duration) tea.Cmd {
	return tea.Tick(delay, func(time.Time) tea.Msg { return feedTickMessage{feed: feed, generation: generation} })
}

// pollAllFeeds starts the first poll of every feed.
func (m *Model) pollAllFeeds() []tea.Cmd {
	commands := make([]tea.Cmd, len(m.feeds))
	for index := range m.feeds {
		commands[index] = m.pollFeed(index)
	}
	return commands
}

// pollFeed runs the feed's Poll in the returned command, which is a background goroutine.
func (m *Model) pollFeed(index int) tea.Cmd {
	poll := m.feeds[index].spec.Poll
	return func() tea.Msg {
		events, err := poll()
		return feedPolledMessage{feed: index, events: events, err: err}
	}
}

// feedPolled delivers the events of a poll that the feed has not returned before, and starts the
// feed's next timer, which makes any earlier timer of the feed out of date.
func (m *Model) feedPolled(message feedPolledMessage) tea.Cmd {
	feed := m.feeds[message.feed]
	next := m.scheduleFeedPoll(message.feed)
	if message.err != nil {
		return next
	}
	var fresh []Event
	for _, event := range message.events {
		isNew := event.ID == "" || feed.seen.add(event.ID)
		if isNew && feed.baselined {
			fresh = append(fresh, event)
		}
	}
	feed.baselined = true
	return tea.Batch(m.deliver(stampTimes(fresh, m.now())), next)
}

func (m *Model) scheduleFeedPoll(index int) tea.Cmd {
	if m.startFeedTimer == nil {
		return nil
	}
	feed := m.feeds[index]
	delay := feed.spec.Interval
	if delay == 0 {
		delay = m.refreshInterval
	}
	return m.startFeedTimer(index, feed.timers.restart(), delay)
}

// feedDue handles a feed's timer going off. A timer that has been replaced does nothing.
func (m *Model) feedDue(message feedTickMessage) tea.Cmd {
	if !m.feeds[message.feed].timers.isNewest(message.generation) {
		return nil
	}
	return m.pollFeed(message.feed)
}
