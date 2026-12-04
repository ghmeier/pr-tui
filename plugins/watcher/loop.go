package watcher

import (
	"fmt"
	"strings"
	"sync"
	"time"

	"github.com/ghmeier/pr-tui/internal/plugin"
	"github.com/ghmeier/pr-tui/plugins/agentsessions"
	"github.com/ghmeier/pr-tui/plugins/pullrequests"
)

// The kinds of event the watcher reports, which the Events board shows.
const (
	eventTurn   = "watcher_turn"
	eventFailed = "watcher_failed"
	eventPaused = "watcher_paused"
)

// settleDelay is how long the loop collects events after the first before it starts a turn.
// A test of the whole plugin shortens it.
var settleDelay = 15 * time.Second

// capWindow is the span over which turns are counted against the cap.
const capWindow = time.Hour

// isInteresting says whether the event is one the watcher should wake for: everything that
// happens to a pull request except one appearing, and a session's reply.
func isInteresting(event plugin.Event) bool {
	switch {
	case event.Board == pullrequests.BoardName:
		return event.Kind != pullrequests.EventOpened
	case event.Kind == agentsessions.ReplyKind:
		return true
	}
	return false
}

// turnLoop runs one turn at a time for the events it is given. Events arrive on the update loop,
// which must never wait, so they only join a queue that the loop's own goroutine reads.
type turnLoop struct {
	provider        Provider
	maxTurnsPerHour int
	publish         func(events ...plugin.Event)
	now             func() time.Time
	wait            func(time.Duration) <-chan time.Time
	settle          time.Duration
	// stop ends the goroutine, which tests need and the program never does.
	stop    chan struct{}
	started sync.Once

	mutex  sync.Mutex
	queued []plugin.Event
	// wake has room for one signal, so a sender never blocks and the loop never misses events that
	// were queued while it was busy.
	wake chan struct{}

	// turnStarts and pauseAnnounced belong to the goroutine.
	turnStarts     []time.Time
	pauseAnnounced bool
}

func newTurnLoop(provider Provider, maxTurnsPerHour int, publish func(events ...plugin.Event)) *turnLoop {
	return &turnLoop{
		provider: provider, maxTurnsPerHour: maxTurnsPerHour, publish: publish,
		now: time.Now, wait: time.After, settle: settleDelay,
		stop: make(chan struct{}), wake: make(chan struct{}, 1),
	}
}

// receive queues the events worth waking for. The goroutine starts with the first of them, so a
// program that never gets an event never runs it.
func (loop *turnLoop) receive(events []plugin.Event) {
	var interesting []plugin.Event
	for _, event := range events {
		if isInteresting(event) {
			interesting = append(interesting, event)
		}
	}
	if len(interesting) == 0 {
		return
	}
	loop.mutex.Lock()
	loop.queued = append(loop.queued, interesting...)
	loop.mutex.Unlock()
	loop.started.Do(func() { go loop.run() })
	select {
	case loop.wake <- struct{}{}:
	default:
	}
}

func (loop *turnLoop) take() []plugin.Event {
	loop.mutex.Lock()
	defer loop.mutex.Unlock()
	taken := loop.queued
	loop.queued = nil
	return taken
}

func (loop *turnLoop) hasQueued() bool {
	loop.mutex.Lock()
	defer loop.mutex.Unlock()
	return len(loop.queued) > 0
}

func (loop *turnLoop) run() {
	for loop.awaitEvents() && loop.sleep(loop.settle) && loop.awaitWindow() {
		loop.runTurn(loop.take())
	}
}

// awaitEvents waits until something is queued. It reports false when the loop is stopped.
func (loop *turnLoop) awaitEvents() bool {
	for !loop.hasQueued() {
		select {
		case <-loop.wake:
		case <-loop.stop:
			return false
		}
	}
	return true
}

// sleep waits for the duration, and reports false when the loop is stopped first.
func (loop *turnLoop) sleep(duration time.Duration) bool {
	select {
	case <-loop.wait(duration):
		return true
	case <-loop.stop:
		return false
	}
}

// awaitWindow waits until the cap allows a turn, and says once that it is waiting. Events keep
// queueing meanwhile, so the turn that follows has all of them.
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
		if !loop.sleep(remaining) {
			return false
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

// runTurn wakes the provider with the events and reports what came of it. Events of a failed
// turn are not tried again, because a turn that fails for every batch would never stop.
func (loop *turnLoop) runTurn(events []plugin.Event) {
	now := loop.now()
	loop.turnStarts = append(loop.turnStarts, now)
	loop.pauseAnnounced = false
	reply, err := loop.provider.Wake(promptFor(now, events))
	if err != nil {
		message := strings.TrimSpace(err.Error())
		loop.publish(plugin.Event{Board: pluginName, Kind: eventFailed, Summary: "turn failed: " + firstLine(message), Detail: message})
		return
	}
	reply = strings.TrimSpace(reply)
	summary := firstLine(reply)
	if summary == "" {
		summary = "no reply"
	}
	loop.publish(plugin.Event{Board: pluginName, Kind: eventTurn, Summary: summary, Detail: reply})
}

func firstLine(text string) string {
	line, _, _ := strings.Cut(text, "\n")
	return line
}
