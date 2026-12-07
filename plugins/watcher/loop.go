package watcher

import (
	"fmt"
	"slices"
	"strings"
	"sync"
	"time"

	"github.com/ghmeier/pr-tui/internal/plugin"
	"github.com/ghmeier/pr-tui/plugins/agentsessions"
	"github.com/ghmeier/pr-tui/plugins/pullrequests"
)

// The kinds of event the watcher reports, which the Events board shows. The Watcher board also
// reloads when it sees one.
const (
	eventTurn      = "watcher_turn"
	eventFailed    = "watcher_failed"
	eventPaused    = "watcher_paused"
	eventSuggested = "watcher_suggested"
)

// settleDelay is how long the loop waits without a new event before it starts a turn, so that a
// burst of related events becomes one turn. A test of the whole plugin shortens it.
var settleDelay = 30 * time.Second

// settleCeiling is the longest the loop keeps waiting for quiet, counted from when it starts, so
// that events that never stop arriving cannot keep a turn from starting.
const settleCeiling = 2 * time.Minute

// capWindow is the span over which turns are counted against the cap.
const capWindow = time.Hour

// keptTurns is how many finished turns the loop remembers for the Watcher board.
const keptTurns = 200

// isInteresting says whether the event is one the watcher should wake for: everything that
// happens to a pull request except one appearing, one leaving before it is known whether it was
// merged or closed, one closed without merging, and a session's reply.
func isInteresting(event plugin.Event) bool {
	switch {
	case event.Board == pullrequests.BoardName:
		return event.Kind != pullrequests.EventOpened && event.Kind != pullrequests.EventLeft && event.Kind != pullrequests.EventClosed
	case event.Kind == agentsessions.ReplyKind:
		return true
	}
	return false
}

// turnLoop runs one turn at a time for the events and messages it is given. They arrive on the
// update loop, which must never wait, so they only join a queue that the loop's own goroutine
// reads.
type turnLoop struct {
	provider        Provider
	maxTurnsPerHour int
	publish         func(events ...plugin.Event)
	now             func() time.Time
	wait            func(time.Duration) <-chan time.Time
	settle          time.Duration
	settleCeiling   time.Duration
	// inScope, when set, decides which events may wake the loop. It runs where receive is called.
	inScope func(event plugin.Event) bool
	// stop ends the goroutine, which tests need and the program never does.
	stop    chan struct{}
	started sync.Once

	mutex  sync.Mutex
	queued []plugin.Event
	// receivedEvents counts every event ever queued, so a wait can tell new events from a signal
	// about events it already knows of.
	receivedEvents int
	messages       []string
	paused         bool
	// working is set while a turn is with the provider.
	working bool
	// pausedSince is when waking was last paused.
	pausedSince time.Time
	// finished are the finished turns, newest first. The slice is replaced rather than changed, so
	// a reader can keep what it was given.
	finished     []turn
	turnSequence int
	// wake has room for one signal, so a sender never blocks and the loop never misses work that
	// was queued while it was busy.
	wake chan struct{}
	// urgent is signalled for a message from the person, which ends a wait for more events.
	urgent chan struct{}

	// turnStarts and pauseAnnounced belong to the goroutine.
	turnStarts     []time.Time
	pauseAnnounced bool
}

func newTurnLoop(provider Provider, maxTurnsPerHour int, publish func(events ...plugin.Event)) *turnLoop {
	return &turnLoop{
		provider: provider, maxTurnsPerHour: maxTurnsPerHour, publish: publish,
		now: time.Now, wait: time.After, settle: settleDelay, settleCeiling: settleCeiling,
		stop: make(chan struct{}), wake: make(chan struct{}, 1), urgent: make(chan struct{}, 1),
	}
}

// receive queues the events worth waking for. The goroutine starts with the first of them, so a
// program that never gets an event never runs it.
func (loop *turnLoop) receive(events []plugin.Event) {
	var interesting []plugin.Event
	for _, event := range events {
		if isInteresting(event) && (loop.inScope == nil || loop.inScope(event)) {
			interesting = append(interesting, event)
		}
	}
	if len(interesting) == 0 {
		return
	}
	loop.mutex.Lock()
	loop.queued = append(loop.queued, interesting...)
	loop.receivedEvents += len(interesting)
	loop.mutex.Unlock()
	loop.signal(loop.wake)
}

// sendMessage queues text from the person. It starts a turn without waiting for the quiet period
// or for the hourly cap, unless waking is paused.
func (loop *turnLoop) sendMessage(text string) {
	loop.mutex.Lock()
	loop.messages = append(loop.messages, text)
	loop.mutex.Unlock()
	loop.signal(loop.urgent)
	loop.signal(loop.wake)
}

// togglePause pauses waking, or resumes it, and reports whether it is now paused. Events and
// messages keep queueing while it is paused.
func (loop *turnLoop) togglePause() bool {
	loop.mutex.Lock()
	loop.paused = !loop.paused
	loop.pausedSince = loop.now()
	paused := loop.paused
	loop.mutex.Unlock()
	if !paused {
		loop.signal(loop.wake)
	}
	return paused
}

// pauseState says whether waking is paused, and since when.
func (loop *turnLoop) pauseState() (paused bool, since time.Time) {
	loop.mutex.Lock()
	defer loop.mutex.Unlock()
	return loop.paused, loop.pausedSince
}

// conversation is what the chat shows of the loop at one moment.
type conversation struct {
	// turns are the finished turns, newest first.
	turns []turn
	// queued are the messages that no turn has taken yet, oldest first.
	queued  []string
	working bool
	paused  bool
}

// conversation copies the loop's state for the chat, under one lock so that it is consistent.
func (loop *turnLoop) conversation() conversation {
	loop.mutex.Lock()
	defer loop.mutex.Unlock()
	return conversation{
		turns: slices.Clone(loop.finished), queued: slices.Clone(loop.messages),
		working: loop.working, paused: loop.paused,
	}
}

func (loop *turnLoop) signal(channel chan struct{}) {
	loop.started.Do(func() { go loop.run() })
	select {
	case channel <- struct{}{}:
	default:
	}
}

// take hands over everything queued and marks a turn as running in the same lock, so that the chat
// never sees messages that left the queue while no turn is working on them.
func (loop *turnLoop) take() (events []plugin.Event, messages []string) {
	loop.mutex.Lock()
	defer loop.mutex.Unlock()
	events, messages = loop.queued, loop.messages
	loop.queued, loop.messages = nil, nil
	loop.working = true
	return events, messages
}

func (loop *turnLoop) hasQueued() bool {
	loop.mutex.Lock()
	defer loop.mutex.Unlock()
	return len(loop.queued) > 0
}

func (loop *turnLoop) eventCount() int {
	loop.mutex.Lock()
	defer loop.mutex.Unlock()
	return loop.receivedEvents
}

func (loop *turnLoop) hasMessages() bool {
	loop.mutex.Lock()
	defer loop.mutex.Unlock()
	return len(loop.messages) > 0
}

func (loop *turnLoop) isPaused() bool {
	paused, _ := loop.pauseState()
	return paused
}

func (loop *turnLoop) run() {
	for loop.awaitWork() {
		if loop.readyToStart() {
			loop.runTurn(loop.take())
		}
	}
}

// awaitWork waits until something is queued and waking is not paused. It reports false when the
// loop is stopped.
func (loop *turnLoop) awaitWork() bool {
	for {
		select {
		case <-loop.stop:
			return false
		default:
		}
		loop.mutex.Lock()
		ready := !loop.paused && (len(loop.queued) > 0 || len(loop.messages) > 0)
		loop.mutex.Unlock()
		if ready {
			return true
		}
		select {
		case <-loop.wake:
		case <-loop.stop:
			return false
		}
	}
}

// readyToStart waits out the quiet period and the cap, except for a message from the person, and
// reports whether a turn may start now. It is false when waking was paused meanwhile or the loop
// was stopped.
func (loop *turnLoop) readyToStart() bool {
	if !loop.hasMessages() && !loop.awaitQuiet() {
		return false
	}
	if loop.isPaused() {
		return false
	}
	return loop.hasMessages() || loop.awaitWindow()
}

// awaitQuiet waits until no event has arrived for the settle time, restarting the wait for each new
// one, but never past the ceiling counted from now. A message from the person ends it at once. It
// reports false when the loop is stopped first.
func (loop *turnLoop) awaitQuiet() bool {
	deadline := loop.now().Add(loop.settleCeiling)
	elapsed := loop.wait(loop.settle)
	seenEvents := loop.eventCount()
	for {
		select {
		case <-elapsed:
			return true
		case <-loop.stop:
			return false
		case <-loop.urgent:
			if loop.hasMessages() {
				return true
			}
		case <-loop.wake:
			// The signal for the events that started this wait may arrive after it began, and
			// must not restart it.
			if count := loop.eventCount(); count == seenEvents {
				continue
			} else {
				seenEvents = count
			}
			remaining := deadline.Sub(loop.now())
			if remaining <= 0 {
				return true
			}
			elapsed = loop.wait(min(loop.settle, remaining))
		}
	}
}

// sleep waits for the duration, or until a message from the person arrives, and reports false
// when the loop is stopped first.
func (loop *turnLoop) sleep(duration time.Duration) bool {
	elapsed := loop.wait(duration)
	for {
		select {
		case <-elapsed:
			return true
		case <-loop.stop:
			return false
		case <-loop.urgent:
			if loop.hasMessages() {
				return true
			}
		}
	}
}

// awaitWindow waits until the cap allows a turn, and says once that it is waiting. Events keep
// queueing meanwhile, so the turn that follows has all of them. It reports false when the loop is
// stopped or paused, and true early for a message from the person.
func (loop *turnLoop) awaitWindow() bool {
	for {
		remaining := loop.untilTurnAllowed()
		if remaining <= 0 {
			return true
		}
		if !loop.pauseAnnounced {
			loop.pauseAnnounced = true
			resumes := loop.now().Add(remaining).Local().Format("15:04:05")
			loop.publish(plugin.Event{
				Board: pluginName, Kind: eventPaused,
				Summary: fmt.Sprintf("paused after %d turns in an hour; the next turn may run at %s", loop.maxTurnsPerHour, resumes),
			})
		}
		if !loop.sleep(remaining) || loop.isPaused() {
			return false
		}
		if loop.hasMessages() {
			return true
		}
	}
}

// untilTurnAllowed is how long until the hourly cap allows another turn, or zero when it does now.
func (loop *turnLoop) untilTurnAllowed() time.Duration {
	now := loop.now()
	for len(loop.turnStarts) > 0 && now.Sub(loop.turnStarts[0]) >= capWindow {
		loop.turnStarts = loop.turnStarts[1:]
	}
	if len(loop.turnStarts) < loop.maxTurnsPerHour {
		return 0
	}
	return loop.turnStarts[len(loop.turnStarts)-loop.maxTurnsPerHour].Add(capWindow).Sub(now)
}

// runTurn wakes the provider with the events and messages and reports what came of it. Events of a
// failed turn are not tried again, because a turn that fails for every batch would never stop.
func (loop *turnLoop) runTurn(events []plugin.Event, messages []string) {
	now := loop.now()
	loop.turnStarts = append(loop.turnStarts, now)
	loop.pauseAnnounced = false
	finished := turn{started: now, messages: messages}
	reply, err := loop.provider.Wake(promptFor(now, events, messages))
	if err != nil {
		message := strings.TrimSpace(err.Error())
		finished.failure = message
		loop.record(finished)
		loop.publish(plugin.Event{Board: pluginName, Kind: eventFailed, Summary: "turn failed: " + firstLine(message), Detail: message})
		return
	}
	text := strings.TrimSpace(reply.Text)
	finished.reply, finished.toolUses = text, reply.ToolUses
	loop.record(finished)
	loop.publish(plugin.Event{Board: pluginName, Kind: eventTurn, Summary: finished.summary(), Detail: text})
}

// record keeps a finished turn ahead of the earlier ones, dropping the oldest past keptTurns. It
// also ends the turn's working state, in the same lock, so the chat never shows neither.
func (loop *turnLoop) record(finished turn) {
	loop.mutex.Lock()
	defer loop.mutex.Unlock()
	loop.working = false
	loop.turnSequence++
	finished.sequence = loop.turnSequence
	kept := append([]turn{finished}, loop.finished...)
	loop.finished = kept[:min(len(kept), keptTurns)]
}

func firstLine(text string) string {
	line, _, _ := strings.Cut(text, "\n")
	return line
}
