package watcher

import (
	"context"
	"errors"
	"fmt"
	"slices"
	"strings"
	"sync"
	"time"

	"github.com/ghmeier/pr-tui/internal/plugin"
	"github.com/ghmeier/pr-tui/internal/ui"
)

// The kinds of event the watcher reports, which the Events board shows. Only eventSuggested also
// changes the suggestions board.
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

// keptTurns is how many finished turns the loop remembers for the chat.
const keptTurns = 200

// maxQueuedEvents is how many events wait for a turn. While waking is paused, capped, or busy with a
// long turn, older events are dropped so that the queue and the next prompt stay bounded.
const maxQueuedEvents = 200

// turnTimeLimit is the longest a turn may run before the loop gives up on it, so that a hung agent
// cannot stop every later turn. Tests shorten it.
var turnTimeLimit = 10 * time.Minute

// isInteresting says whether the event is one the watcher should wake for: every event except the
// watcher's own, which would wake it again in a loop, and those the person ignores.
func (loop *turnLoop) isInteresting(event plugin.Event) bool {
	if event.Board == pluginName {
		return false
	}
	return !slices.ContainsFunc(loop.ignoredEvents, func(ignored ignoredEvent) bool { return ignored.matches(event) })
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
	ignoredEvents   []ignoredEvent
	// inScope, when set, decides which events may wake the loop. It runs where receive is called.
	inScope func(event plugin.Event) bool
	// stop ends the goroutine, which tests need and the program never does.
	stop    chan struct{}
	started sync.Once
	// quit is cancelled when the program quits, which stops the turn that is running.
	quit       context.Context
	cancelQuit context.CancelFunc

	mutex  sync.Mutex
	queued []plugin.Event
	// droppedEvents counts the events that left the queue unread since the last turn took it.
	droppedEvents int
	// version changes whenever what the chat shows changes, so the chat can tell when to draw again.
	version int
	// receivedEvents counts every event ever queued, so a wait can tell new events from a signal
	// about events it already knows of.
	receivedEvents int
	messages       []string
	paused         bool
	// working is set while a turn is with the provider.
	working bool
	// turnReturned is closed when the turn that is running returns, and is nil before the first
	// turn starts.
	turnReturned chan struct{}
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

func newTurnLoop(provider Provider, maxTurnsPerHour int, ignoredEvents []ignoredEvent, publish func(events ...plugin.Event)) *turnLoop {
	quit, cancelQuit := context.WithCancel(context.Background())
	return &turnLoop{
		quit: quit, cancelQuit: cancelQuit,
		provider: provider, maxTurnsPerHour: maxTurnsPerHour, ignoredEvents: ignoredEvents, publish: publish,
		now: time.Now, wait: time.After, settle: settleDelay, settleCeiling: settleCeiling,
		stop: make(chan struct{}), wake: make(chan struct{}, 1), urgent: make(chan struct{}, 1),
	}
}

// receive queues the events worth waking for and reports whether it queued any. The goroutine
// starts with the first of them, so a program that never gets an event never runs it.
func (loop *turnLoop) receive(events []plugin.Event) bool {
	var interesting []plugin.Event
	for _, event := range events {
		if loop.isInteresting(event) && (loop.inScope == nil || loop.inScope(event)) {
			interesting = append(interesting, event)
		}
	}
	if len(interesting) == 0 {
		return false
	}
	loop.mutex.Lock()
	loop.queued = append(loop.queued, interesting...)
	if excess := len(loop.queued) - maxQueuedEvents; excess > 0 {
		// Copying lets the dropped events be freed, which reslicing would not.
		loop.queued = slices.Clone(loop.queued[excess:])
		loop.droppedEvents += excess
	}
	loop.receivedEvents += len(interesting)
	loop.mutex.Unlock()
	loop.signal(loop.wake)
	return true
}

// sendMessage queues text from the person. It starts a turn without waiting for the quiet period
// or for the hourly cap, unless waking is paused.
func (loop *turnLoop) sendMessage(text string) {
	loop.mutex.Lock()
	loop.messages = append(loop.messages, text)
	loop.version++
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
	loop.version++
	paused := loop.paused
	loop.mutex.Unlock()
	if !paused {
		loop.signal(loop.wake)
	}
	return paused
}

// shutdownGrace is the longest shutdown waits for a running turn to return, so that quitting never
// hangs on an agent that does not stop. Tests shorten it.
var shutdownGrace = 5 * time.Second

// shutdown stops the turn that is running and keeps later ones from starting. It waits, up to
// shutdownGrace, for the turn to return, because the provider stops its agent only while the turn
// is returning, and the program would otherwise exit first and leave the agent running. It is for
// the program quitting.
func (loop *turnLoop) shutdown() {
	loop.cancelQuit()
	loop.mutex.Lock()
	returned := loop.turnReturned
	loop.mutex.Unlock()
	if returned == nil {
		return
	}
	select {
	case <-returned:
	case <-time.After(shutdownGrace):
	}
}

// currentVersion changes whenever the conversation or the pause state does.
func (loop *turnLoop) currentVersion() int {
	loop.mutex.Lock()
	defer loop.mutex.Unlock()
	return loop.version
}

// hasWork says whether the chat has something to watch for: a turn that is running, or events and
// messages that a turn will take, which only happens while waking is not paused.
func (loop *turnLoop) hasWork() bool {
	loop.mutex.Lock()
	defer loop.mutex.Unlock()
	return loop.working || (!loop.paused && (len(loop.queued) > 0 || len(loop.messages) > 0))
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
	// version is the loop's version when this was copied.
	version int
}

// conversation copies the loop's state for the chat, under one lock so that it is consistent.
func (loop *turnLoop) conversation() conversation {
	loop.mutex.Lock()
	defer loop.mutex.Unlock()
	return conversation{
		turns: slices.Clone(loop.finished), queued: slices.Clone(loop.messages),
		working: loop.working, paused: loop.paused, version: loop.version,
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
func (loop *turnLoop) take() (events []plugin.Event, messages []string, droppedEvents int) {
	loop.mutex.Lock()
	defer loop.mutex.Unlock()
	events, messages, droppedEvents = loop.queued, loop.messages, loop.droppedEvents
	loop.queued, loop.messages, loop.droppedEvents = nil, nil, 0
	loop.working = true
	loop.turnReturned = make(chan struct{})
	loop.version++
	return events, messages, droppedEvents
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
		if loop.quit.Err() != nil {
			return
		}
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
			count := loop.eventCount()
			if count == seenEvents {
				continue
			}
			seenEvents = count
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
func (loop *turnLoop) runTurn(events []plugin.Event, messages []string, droppedEvents int) {
	now := loop.now()
	loop.turnStarts = append(loop.turnStarts, now)
	loop.pauseAnnounced = false
	finished := turn{started: now, messages: messages}
	defer loop.endTurn()
	ctx, cancel := context.WithTimeout(loop.quit, turnTimeLimit)
	defer cancel()
	reply, err := loop.provider.Wake(ctx, promptFor(now, events, messages, droppedEvents))
	if err != nil {
		if loop.quit.Err() != nil {
			// The program is quitting, so there is nobody to tell.
			loop.abandonTurn()
			return
		}
		message := strings.TrimSpace(err.Error())
		if errors.Is(ctx.Err(), context.DeadlineExceeded) {
			message = "the turn did not finish within " + describeLimit(turnTimeLimit)
		}
		finished.failure = message
		loop.record(finished)
		loop.publish(plugin.Event{Board: pluginName, Kind: eventFailed, Summary: "turn failed: " + ui.FirstLineOfText(message), Detail: message})
		return
	}
	text := strings.TrimSpace(reply.Text)
	finished.reply, finished.toolUses = text, reply.ToolUses
	loop.record(finished)
	loop.publish(plugin.Event{Board: pluginName, Kind: eventTurn, Summary: finished.summary(), Detail: text})
}

// endTurn tells shutdown that the turn has returned.
func (loop *turnLoop) endTurn() {
	loop.mutex.Lock()
	defer loop.mutex.Unlock()
	close(loop.turnReturned)
}

// record keeps a finished turn ahead of the earlier ones, dropping the oldest past keptTurns. It
// also ends the turn's working state, in the same lock, so the chat never shows neither.
func (loop *turnLoop) record(finished turn) {
	loop.mutex.Lock()
	defer loop.mutex.Unlock()
	loop.working = false
	loop.version++
	loop.turnSequence++
	finished.sequence = loop.turnSequence
	kept := append([]turn{finished}, loop.finished...)
	loop.finished = kept[:min(len(kept), keptTurns)]
}

// abandonTurn ends the working state of a turn that was cut short without recording it.
func (loop *turnLoop) abandonTurn() {
	loop.mutex.Lock()
	defer loop.mutex.Unlock()
	loop.working = false
	loop.version++
}

// describeLimit says a duration in whole minutes when it is, as in "10 minutes".
func describeLimit(limit time.Duration) string {
	if limit%time.Minute == 0 {
		minutes := int(limit / time.Minute)
		if minutes == 1 {
			return "1 minute"
		}
		return fmt.Sprintf("%d minutes", minutes)
	}
	return limit.String()
}
