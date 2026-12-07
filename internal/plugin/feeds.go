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

// AddFeed registers a source of events that the host polls in the background, at the start and
// then at the feed's interval.
func (host *Host) AddFeed(feed Feed) {
	host.feeds = append(host.feeds, pendingFeed{plugin: host.current, feed: feed})
}

// PollFeed polls the named feed now, as after an action whose result will show up in it. It
// returns nil for a name no feed has.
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
	spec            Feed
	seen            seenEvents
	baselined       bool
	timerGeneration int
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
		commands[index] = m.poll(index)
	}
	return commands
}

func (m *Model) poll(index int) tea.Cmd {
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
	feed.timerGeneration++
	delay := feed.spec.Interval
	if delay == 0 {
		delay = m.refreshInterval
	}
	return m.startFeedTimer(index, feed.timerGeneration, delay)
}

// feedDue handles a feed's timer going off. A timer that has been replaced does nothing.
func (m *Model) feedDue(message feedTickMessage) tea.Cmd {
	if message.generation != m.feeds[message.feed].timerGeneration {
		return nil
	}
	return m.poll(message.feed)
}
