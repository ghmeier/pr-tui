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

const (
	eventTurn      = "watcher_turn"
	eventFailed    = "watcher_failed"
	eventPaused    = "watcher_paused"
	eventSuggested = "watcher_suggested"
)

var settleDelay = 30 * time.Second

const settleCeiling = 2 * time.Minute

const capWindow = time.Hour

const keptTurns = 200

const maxQueuedEvents = 200

var turnTimeLimit = 10 * time.Minute

func (loop *turnLoop) isInteresting(event plugin.Event) bool {
	if event.Board == pluginName {
		return false
	}
	return !slices.ContainsFunc(loop.ignoredEvents, func(ignored ignoredEvent) bool { return ignored.matches(event) })
}

type turnLoop struct {
	provider        Provider
	maxTurnsPerHour int
	publish         func(events ...plugin.Event)
	now             func() time.Time
	wait            func(time.Duration) <-chan time.Time
	settle          time.Duration
	settleCeiling   time.Duration
	ignoredEvents   []ignoredEvent
	inScope         func(event plugin.Event) bool
	stop            chan struct{}
	started         sync.Once
	quit            context.Context
	cancelQuit      context.CancelFunc

	mutex          sync.Mutex
	queued         []plugin.Event
	droppedEvents  int
	version        int
	receivedEvents int
	messages       []string
	paused         bool
	working        bool
	turnReturned   chan struct{}
	pausedSince    time.Time
	finished       []turn
	turnSequence   int
	wake           chan struct{}
	urgent         chan struct{}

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
		loop.queued = slices.Clone(loop.queued[excess:])
		loop.droppedEvents += excess
	}
	loop.receivedEvents += len(interesting)
	loop.mutex.Unlock()
	loop.signal(loop.wake)
	return true
}

func (loop *turnLoop) sendMessage(text string) {
	loop.mutex.Lock()
	loop.messages = append(loop.messages, text)
	loop.version++
	loop.mutex.Unlock()
	loop.signal(loop.urgent)
	loop.signal(loop.wake)
}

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

var shutdownGrace = 5 * time.Second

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

func (loop *turnLoop) currentVersion() int {
	loop.mutex.Lock()
	defer loop.mutex.Unlock()
	return loop.version
}

func (loop *turnLoop) hasWork() bool {
	loop.mutex.Lock()
	defer loop.mutex.Unlock()
	return loop.working || (!loop.paused && (len(loop.queued) > 0 || len(loop.messages) > 0))
}

func (loop *turnLoop) pauseState() (paused bool, since time.Time) {
	loop.mutex.Lock()
	defer loop.mutex.Unlock()
	return loop.paused, loop.pausedSince
}

type conversation struct {
	turns   []turn
	queued  []string
	working bool
	paused  bool
	version int
}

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

func (loop *turnLoop) readyToStart() bool {
	if !loop.hasMessages() && !loop.awaitQuiet() {
		return false
	}
	if loop.isPaused() {
		return false
	}
	return loop.hasMessages() || loop.awaitWindow()
}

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

func (loop *turnLoop) endTurn() {
	loop.mutex.Lock()
	defer loop.mutex.Unlock()
	close(loop.turnReturned)
}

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

func (loop *turnLoop) abandonTurn() {
	loop.mutex.Lock()
	defer loop.mutex.Unlock()
	loop.working = false
	loop.version++
}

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
