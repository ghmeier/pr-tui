package plugin

import (
	"slices"
	"time"

	tea "github.com/charmbracelet/bubbletea"

	"github.com/ghmeier/pr-tui/internal/ui"
)

// seenEventLimit is how many event IDs a feed remembers at least. A source lists only its recent
// events, so the oldest IDs can be forgotten without delivering anything twice, but a poll that
// lists more than this keeps all of its own.
const seenEventLimit = 5000

// startMargin is how much earlier than the first poll an event may be dated and still be
// delivered, which covers a clock on the source that runs behind this machine's.
const startMargin = 5 * time.Minute

// catchUpWindow is how far back the first poll after a restart delivers events that happened while
// prs was closed.
const catchUpWindow = 24 * time.Hour

type pendingFeed struct {
	plugin string
	feed   Feed
}

// AddFeed registers a source of events. The host calls its Poll on a background goroutine once
// the program starts, and then every Interval after each poll finishes. The first poll of a feed
// that has never run only records which events the source already lists, so the events that
// existed before are not delivered; every later poll delivers the events whose ID it has not seen.
//
// The host remembers each feed by its Name in a file of its own for each configuration file, in the
// state directory ($XDG_STATE_HOME/prs, or ~/.local/state/prs). It saves the IDs the feed has seen
// and when its last successful poll started, so the first poll after prs starts again also delivers
// the events that appeared while it was closed. It delivers an event whose ID it has not seen and
// that is dated within the last 24 hours and no earlier than the saved start, less a small margin
// for a clock that runs behind. The saved start is that of the last successful poll that was saved,
// which can be older than the last poll itself. An event with no Time is recorded and not delivered
// then, because it cannot be placed. Keep the Name of a feed stable, and give an event the ID the
// source gives it, since a changed name loses what was remembered and an event without an ID cannot
// be recognised as seen. Call it from Setup. A feed without a Name or a Poll, with a negative Interval, or with the
// name of another feed is an error when the host starts.
func (host *Host) AddFeed(feed Feed) {
	host.feeds = append(host.feeds, pendingFeed{plugin: host.current, feed: feed})
}

// PollFeed returns a command that polls the named feed now instead of waiting for its timer, as
// an action does when its result will show up in the feed. Return it as Effect.After, so that it
// runs once the action's command has succeeded. It returns nil for a name no feed has. The poll
// delivers events like any other, except that the first poll of a feed that has no remembered state
// only records them.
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
	spec Feed
	// plugin is the plugin that added the feed, whose boards show a failed poll.
	plugin    string
	seen      seenEvents
	baselined bool
	// restored is true from the start of a feed that has a saved record until its first poll
	// finishes. That poll delivers what happened while prs was closed.
	restored bool
	// lastPollStart is when the last successful poll started, from the saved record until a poll of
	// this run succeeds. It is zero for a feed that has not had one.
	lastPollStart time.Time
	// baselineStart is when the poll that became the baseline started. Events dated before it are
	// not delivered.
	baselineStart time.Time
	// polling is true while a poll runs, and pollAgain asks for one more when it finishes.
	polling, pollAgain bool
	pollStarted        time.Time
	timers             timerSeries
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
	return true
}

// trim forgets the oldest IDs until at most the larger of seenEventLimit and twice the size of the
// poll remain, never an ID that the poll returned, because that would deliver it again at the next
// poll.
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

// pollAllFeeds starts the first poll of every feed.
func (m *Model) pollAllFeeds() []tea.Cmd {
	commands := make([]tea.Cmd, len(m.feeds))
	for index := range m.feeds {
		commands[index] = m.requestPoll(index)
	}
	return commands
}

// requestPoll starts a poll of the feed, unless one is running, in which case it asks for another
// when that one finishes. So a feed never has two polls at once, and a poll asked for before the
// first has finished cannot become the baseline in its place.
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

// feedPolled delivers the events of a poll that the feed has not returned before, reports the poll's
// error on the boards of the plugin that added the feed, and starts what comes next: the poll that
// was asked for meanwhile, or else the feed's next timer.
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
			// Recording nothing as the baseline would deliver the whole history at the next poll.
			return next
		}
	}
	catchingUp := feed.restored
	firstEver := !feed.baselined && !feed.restored
	// A poll with an error may lack the events of the source that failed, so the catch-up goes on
	// with the next poll, using the same earliest time.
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

// catchUpStart is the earliest time of an event that the first poll after a restart delivers: just
// before the last poll that was saved, but never more than catchUpWindow ago.
func (m *Model) catchUpStart(feed *feedState) time.Time {
	earliest := feed.lastPollStart.Add(-startMargin)
	if oldest := m.now().Add(-catchUpWindow); earliest.Before(oldest) {
		return oldest
	}
	return earliest
}

// rememberFeed saves what the feed has seen after a poll that listed an event it had not seen, and
// after the first successful poll of a feed with no record. The saved start time is that of the last
// successful poll, so a poll with an error saves the IDs it delivered without moving it. A poll that
// changed nothing writes nothing, so a quiet feed does not touch the disk, and the older start time
// it leaves is harmless because events it has already seen are never delivered twice.
func (m *Model) rememberFeed(feed *feedState, succeeded, sawNewID bool) tea.Cmd {
	if m.feedFile == nil || feed.lastPollStart.IsZero() {
		return nil
	}
	if !sawNewID && (!succeeded || m.feedFile.has(feed.spec.Name)) {
		return nil
	}
	return m.feedFile.remember(feed.spec.Name, feedRecord{LastPollStart: feed.lastPollStart, Seen: slices.Clone(feed.seen.order)})
}

// reportFeedFailure shows a failed poll on every board of the plugin that added the feed, except
// one whose notice belongs to a command that is still running.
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

// feedDue handles a feed's timer going off. A timer that has been replaced does nothing.
func (m *Model) feedDue(message feedTickMessage) tea.Cmd {
	if !m.feeds[message.feed].timers.isNewest(message.generation) {
		return nil
	}
	return m.requestPoll(message.feed)
}
