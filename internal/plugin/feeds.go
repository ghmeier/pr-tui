package plugin

import (
	"slices"
	"time"

	tea "github.com/charmbracelet/bubbletea"

	"github.com/ghmeier/pr-tui/internal/ui"
)

const seenEventLimit = 5000

// The source's clock may run behind this machine's.
const startMargin = 5 * time.Minute

const catchUpWindow = 24 * time.Hour

type pendingFeed struct {
	plugin string
	feed   Feed
}

func (host *Host) AddFeed(feed Feed) {
	host.feeds = append(host.feeds, pendingFeed{plugin: host.current, feed: feed})
}

func (host *Host) PollFeed(name string) tea.Cmd {
	index := slices.IndexFunc(host.feeds, func(added pendingFeed) bool { return added.feed.Name == name })
	if index < 0 {
		return nil
	}
	return func() tea.Msg { return pollFeedMessage{feed: index} }
}

type pollFeedMessage struct{ feed int }

type feedPolledMessage struct {
	feed   int
	events []Event
	err    error
}

type feedTickMessage struct {
	feed       int
	generation int
}

type feedState struct {
	spec               Feed
	plugin             string
	seen               seenEvents
	baselined          bool
	restored           bool
	lastPollStart      time.Time
	baselineStart      time.Time
	polling, pollAgain bool
	pollStarted        time.Time
	timers             timerSeries
}

type seenEvents struct {
	order []string
	set   map[string]bool
}

func (seen *seenEvents) add(id string) bool {
	if seen.set[id] {
		return false
	}
	if seen.set == nil {
		seen.set = map[string]bool{}
	}
	seen.set[id] = true
	seen.order = append(seen.order, id)
	return true
}

func (seen *seenEvents) trim(polled map[string]bool) {
	excess := len(seen.order) - max(seenEventLimit, 2*len(polled))
	if excess <= 0 {
		return
	}
	kept := seen.order[:0]
	for _, id := range seen.order {
		if excess > 0 && !polled[id] {
			delete(seen.set, id)
			excess--
			continue
		}
		kept = append(kept, id)
	}
	seen.order = kept
}

func startFeedTimer(feed, generation int, delay time.Duration) tea.Cmd {
	return tea.Tick(delay, func(time.Time) tea.Msg { return feedTickMessage{feed: feed, generation: generation} })
}

func (m *Model) pollAllFeeds() []tea.Cmd {
	commands := make([]tea.Cmd, len(m.feeds))
	for index := range m.feeds {
		commands[index] = m.requestPoll(index)
	}
	return commands
}

func (m *Model) requestPoll(index int) tea.Cmd {
	feed := m.feeds[index]
	if feed.polling {
		feed.pollAgain = true
		return nil
	}
	feed.polling = true
	feed.pollStarted = m.now()
	poll := feed.spec.Poll
	return func() tea.Msg {
		events, err := poll()
		return feedPolledMessage{feed: index, events: events, err: err}
	}
}

func (m *Model) feedPolled(message feedPolledMessage) tea.Cmd {
	feed := m.feeds[message.feed]
	started := feed.pollStarted
	feed.polling = false
	next := m.scheduleFeedPoll(message.feed)
	if feed.pollAgain {
		feed.pollAgain = false
		next = m.requestPoll(message.feed)
	}
	if message.err != nil {
		m.reportFeedFailure(feed, message.err)
		if len(message.events) == 0 {
			return next
		}
	}
	catchingUp := feed.restored
	firstEver := !feed.baselined && !feed.restored
	catchUpFinished := catchingUp && message.err == nil
	if catchUpFinished || firstEver {
		feed.baselineStart = started
	}
	earliest := feed.baselineStart.Add(-startMargin)
	if catchingUp {
		earliest = m.catchUpStart(feed)
	}
	polled := make(map[string]bool, len(message.events))
	var fresh []Event
	sawNewID := false
	for _, event := range message.events {
		isNew := event.ID == ""
		if event.ID != "" {
			isNew = feed.seen.add(event.ID)
			sawNewID = sawNewID || isNew
			polled[event.ID] = true
		}
		happenedBefore := !event.Time.IsZero() && event.Time.Before(earliest)
		cannotBePlaced := catchingUp && event.Time.IsZero()
		if isNew && !firstEver && !happenedBefore && !cannotBePlaced {
			fresh = append(fresh, event)
		}
	}
	feed.seen.trim(polled)
	feed.baselined = true
	feed.restored = catchingUp && !catchUpFinished
	if message.err == nil {
		feed.lastPollStart = started
	}
	return tea.Batch(m.deliver(stampTimes(fresh, m.now())), m.rememberFeed(feed, message.err == nil, sawNewID), next)
}

func (m *Model) catchUpStart(feed *feedState) time.Time {
	earliest := feed.lastPollStart.Add(-startMargin)
	if oldest := m.now().Add(-catchUpWindow); earliest.Before(oldest) {
		return oldest
	}
	return earliest
}

func (m *Model) rememberFeed(feed *feedState, succeeded, sawNewID bool) tea.Cmd {
	if m.feedFile == nil || feed.lastPollStart.IsZero() {
		return nil
	}
	if !sawNewID && (!succeeded || m.feedFile.has(feed.spec.Name)) {
		return nil
	}
	return m.feedFile.remember(feed.spec.Name, feedRecord{LastPollStart: feed.lastPollStart, Seen: slices.Clone(feed.seen.order)})
}

func (m *Model) reportFeedFailure(feed *feedState, err error) {
	for _, board := range m.boards {
		if board.owner == feed.plugin && board.running == 0 {
			board.reportFailure("Events failed: " + ui.FirstLine(err))
		}
	}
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

func (m *Model) feedDue(message feedTickMessage) tea.Cmd {
	if !m.feeds[message.feed].timers.isNewest(message.generation) {
		return nil
	}
	return m.requestPoll(message.feed)
}
