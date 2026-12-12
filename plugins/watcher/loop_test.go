package watcher

import (
	"context"
	"errors"
	"fmt"
	"slices"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/ghmeier/pr-tui/internal/plugin"
	"github.com/ghmeier/pr-tui/plugins/pullrequests"
)

func TestEventsOfInterestWakeOneTurnAfterTheQuietPeriodWithTheWholeBatchInOnePrompt(t *testing.T) {
	fixture := newHarness(t, 30)
	failed := pullRequestEvent(pullrequests.EventCIFailed, "acme/storefront#1: CI failed")
	failed.Detail = "first line of detail\nsecond line of detail"
	conflict := pullRequestEvent(pullrequests.EventConflict, "acme/storefront#2: has merge conflicts")
	reply := replyEvent("storefront-1: Fixed the test.")

	fixture.loop.receive([]plugin.Event{failed, conflict, reply})
	fixture.awaitWaits(1)
	select {
	case prompt := <-fixture.provider.prompts:
		t.Fatalf("a turn started before the quiet period ended: %q", prompt)
	default:
	}
	fixture.tick()
	prompt := fixture.nextPrompt()
	fixture.nextPublished()

	timeOf := reportedAt.Local().Format("15:04:05")
	for _, expected := range []string{
		timeOf + " ci_failed acme/storefront#1: CI failed", "    first line of detail\n    second line of detail",
		timeOf + " conflict acme/storefront#2: has merge conflicts", timeOf + " session_reply storefront-1: Fixed the test.",
		"Use the prs tools to look closer before acting.",
	} {
		if !strings.Contains(prompt, expected) {
			t.Fatalf("prompt lacks %q:\n%s", expected, prompt)
		}
	}
	if waits := fixture.requestedWaits(); !slices.Equal(waits, []time.Duration{fixture.loop.settle}) {
		t.Fatalf("waits = %v, settle = %v", waits, fixture.loop.settle)
	}
	select {
	case second := <-fixture.provider.prompts:
		t.Fatalf("a second turn started: %q", second)
	default:
	}
}

func TestAnEventDuringTheQuietPeriodRestartsTheWaitAndSharesTheTurn(t *testing.T) {
	fixture := newHarness(t, 30)
	first := pullRequestEvent(pullrequests.EventCIFailed, "acme/storefront#1: CI failed")
	second := pullRequestEvent(pullrequests.EventConflict, "acme/storefront#2: has merge conflicts")

	fixture.loop.receive([]plugin.Event{first})
	fixture.awaitWaits(1)
	fixture.advance(fixture.loop.settle / 2)
	fixture.loop.receive([]plugin.Event{second})
	fixture.awaitWaits(2)
	select {
	case prompt := <-fixture.provider.prompts:
		t.Fatalf("a turn started before the quiet period ended: %q", prompt)
	default:
	}
	fixture.tick()
	prompt := fixture.nextPrompt()
	fixture.nextPublished()

	if waits := fixture.requestedWaits(); !slices.Equal(waits, []time.Duration{fixture.loop.settle, fixture.loop.settle}) {
		t.Fatalf("waits = %v", waits)
	}
	if !strings.Contains(prompt, first.Summary) || !strings.Contains(prompt, second.Summary) {
		t.Fatalf("prompt = %q", prompt)
	}
}

func TestASignalWithoutNewEventsDoesNotRestartTheQuietPeriod(t *testing.T) {
	fixture := newHarness(t, 30)
	event := pullRequestEvent(pullrequests.EventCIFailed, "acme/storefront#1: CI failed")

	fixture.loop.receive([]plugin.Event{event})
	fixture.awaitWaits(1)

	fixture.loop.signal(fixture.loop.wake)
	eventually(t, "the loop never took the signal", func() bool { return len(fixture.loop.wake) == 0 })
	fixture.tick()
	prompt := fixture.nextPrompt()
	fixture.nextPublished()

	if waits := fixture.requestedWaits(); !slices.Equal(waits, []time.Duration{fixture.loop.settle}) {
		t.Fatalf("waits = %v, settle = %v", waits, fixture.loop.settle)
	}
	if !strings.Contains(prompt, event.Summary) {
		t.Fatalf("prompt = %q", prompt)
	}
}

func TestEventsThatKeepArrivingDoNotDelayTheTurnPastTheCeiling(t *testing.T) {
	fixture := newHarness(t, 30)
	first := pullRequestEvent(pullrequests.EventCIFailed, "acme/storefront#1: CI failed")
	late := pullRequestEvent(pullrequests.EventConflict, "acme/storefront#2: has merge conflicts")
	secondsLeft := 20 * time.Second

	fixture.loop.receive([]plugin.Event{first})
	fixture.awaitWaits(1)
	fixture.advance(fixture.loop.settleCeiling - secondsLeft)
	fixture.loop.receive([]plugin.Event{late})
	fixture.awaitWaits(2)
	fixture.tick()
	fixture.nextPrompt()
	fixture.nextPublished()

	if elapsed := fixture.now().Sub(fixture.start); elapsed != fixture.loop.settleCeiling {
		t.Fatalf("the turn started after %v, ceiling %v", elapsed, fixture.loop.settleCeiling)
	}
}

func TestWatcherNeverWakesForItsOwnEventsOrIgnoredOnes(t *testing.T) {
	fixture := newHarness(t, 30)
	fixture.loop.ignoredEvents = append(fixture.loop.ignoredEvents,
		ignoredEvent{board: "workflows:CI", kind: "run_started"}, ignoredEvent{board: "workflows:Lint"})

	fixture.loop.receive([]plugin.Event{
		pullRequestEvent(pullrequests.EventOpened, "acme/storefront#3: opened"),
		{Board: pluginName, Kind: eventTurn, Summary: "Nothing to do"},
		{Board: pluginName, Kind: eventSuggested, Summary: "Suggested a merge"},
		{Board: "workflows:CI", Kind: "run_started", Summary: "CI started"},
		{Board: "workflows:Lint", Kind: "run_failed", Summary: "Lint failed"},
	})

	if fixture.loop.hasQueued() || len(fixture.requestedWaits()) != 0 {
		t.Fatalf("queued = %v, waits = %v", fixture.loop.queued, fixture.requestedWaits())
	}
}

func TestEventFromAnotherBoardWakesTheWatcherUnlessAnIgnoredEntryMatchesItsKind(t *testing.T) {
	fixture := newHarness(t, 30)
	fixture.loop.ignoredEvents = append(fixture.loop.ignoredEvents, ignoredEvent{board: "workflows:CI", kind: "run_started"})
	failed := plugin.Event{Board: "workflows:Deploys", Kind: "run_failed", Summary: "Deploy failed"}
	otherKind := plugin.Event{Board: "workflows:CI", Kind: "run_failed", Summary: "CI failed"}

	fixture.loop.receive([]plugin.Event{failed, otherKind})
	fixture.tick()

	prompt := fixture.nextPrompt()
	if !strings.Contains(prompt, failed.Summary) || !strings.Contains(prompt, otherKind.Summary) {
		t.Fatalf("prompt = %q", prompt)
	}
}

func TestEventsDuringATurnWaitForTheNextTurn(t *testing.T) {
	fixture := newHarness(t, 30)
	fixture.provider.release = make(chan struct{})
	first := pullRequestEvent(pullrequests.EventCIFailed, "acme/storefront#1: CI failed")
	second := pullRequestEvent(pullrequests.EventChangesRequested, "acme/storefront#2: changes requested")

	fixture.loop.receive([]plugin.Event{first})
	fixture.tick()
	firstPrompt := fixture.nextPrompt()
	fixture.loop.receive([]plugin.Event{second})
	fixture.provider.release <- struct{}{}
	fixture.nextPublished()
	fixture.tick()
	secondPrompt := fixture.nextPrompt()
	fixture.provider.release <- struct{}{}

	if !strings.Contains(firstPrompt, first.Summary) || strings.Contains(firstPrompt, second.Summary) {
		t.Fatalf("first prompt = %q", firstPrompt)
	}
	if !strings.Contains(secondPrompt, second.Summary) || strings.Contains(secondPrompt, first.Summary) {
		t.Fatalf("second prompt = %q", secondPrompt)
	}
}

func TestHourlyCapPausesTurnsOnceAndTheyResumeWhenTheWindowAllows(t *testing.T) {
	fixture := newHarness(t, 2)
	for _, summary := range []string{"acme/storefront#1: CI failed", "acme/storefront#2: CI failed"} {
		_, result := fixture.completeTurn(pullRequestEvent(pullrequests.EventCIFailed, summary))
		if result.Kind != eventTurn {
			t.Fatalf("result = %+v", result)
		}
	}
	third := pullRequestEvent(pullrequests.EventCIFailed, "acme/storefront#3: CI failed")
	fourth := pullRequestEvent(pullrequests.EventConflict, "acme/storefront#4: has merge conflicts")

	fixture.loop.receive([]plugin.Event{third})
	fixture.tick()
	paused := fixture.nextPublished()
	fixture.loop.receive([]plugin.Event{fourth})
	select {
	case prompt := <-fixture.provider.prompts:
		t.Fatalf("a turn started over the cap: %q", prompt)
	default:
	}
	fixture.tick()
	prompt := fixture.nextPrompt()
	fixture.nextPublished()

	if paused.Kind != eventPaused || paused.Board != pluginName {
		t.Fatalf("paused = %+v", paused)
	}
	expectedResume := fixture.start.Add(fixture.loop.settle + time.Hour).Local().Format("15:04:05")
	if !strings.Contains(paused.Summary, expectedResume) {
		t.Fatalf("summary %q does not say when turns resume (%s)", paused.Summary, expectedResume)
	}
	if !strings.Contains(prompt, third.Summary) || !strings.Contains(prompt, fourth.Summary) {
		t.Fatalf("prompt after the pause = %q", prompt)
	}
	if pauses := strings.Count(strings.Join(fixture.events.kinds(), " "), eventPaused); pauses != 1 {
		t.Fatalf("published kinds = %v", fixture.events.kinds())
	}
}

func TestTurnsUnderTheCapPublishNoPause(t *testing.T) {
	fixture := newHarness(t, 2)

	fixture.completeTurn(pullRequestEvent(pullrequests.EventCIFailed, "acme/storefront#1: CI failed"))
	fixture.completeTurn(pullRequestEvent(pullrequests.EventCIFailed, "acme/storefront#2: CI failed"))

	if kinds := fixture.events.kinds(); len(kinds) != 2 || kinds[0] != eventTurn || kinds[1] != eventTurn {
		t.Fatalf("published kinds = %v", kinds)
	}
}

func TestSuccessfulTurnPublishesTheFirstLineOfTheReplyAndKeepsAllOfIt(t *testing.T) {
	fixture := newHarness(t, 30)
	fixture.provider.setOutcome("Messaged storefront-1 about the failure.\nIt should look at the sign-in test.\n", nil)

	_, result := fixture.completeTurn(pullRequestEvent(pullrequests.EventCIFailed, "acme/storefront#1: CI failed"))

	if result.Board != pluginName || result.Kind != eventTurn || result.Summary != "Messaged storefront-1 about the failure." ||
		result.Detail != "Messaged storefront-1 about the failure.\nIt should look at the sign-in test." {
		t.Fatalf("result = %+v", result)
	}
}

func TestTurnStartedByAMessageKeepsTheMessageAndTheToolsTheAgentCalled(t *testing.T) {
	fixture := newHarness(t, 30)
	calls := []ToolUse{{Name: "list_pull_requests"}, {Name: "message_session", Input: `{"id":"storefront-1"}`, Failed: true}}
	fixture.provider.setToolUses(calls...)

	fixture.loop.sendMessage("check on storefront-1")
	fixture.nextPrompt()
	fixture.nextPublished()

	recorded := fixture.loop.conversation().turns
	if len(recorded) != 1 || !slices.Equal(recorded[0].messages, []string{"check on storefront-1"}) || !slices.Equal(recorded[0].toolUses, calls) {
		t.Fatalf("recorded turns = %+v", recorded)
	}
}

func TestFailedTurnPublishesTheError(t *testing.T) {
	fixture := newHarness(t, 30)
	fixture.provider.setOutcome("", errors.New("claude is not logged in"))

	_, result := fixture.completeTurn(pullRequestEvent(pullrequests.EventCIFailed, "acme/storefront#1: CI failed"))

	if result.Board != pluginName || result.Kind != eventFailed || !strings.Contains(result.Summary, "claude is not logged in") ||
		result.Detail != "claude is not logged in" {
		t.Fatalf("result = %+v", result)
	}
}

func TestTakingQueuedMessagesMarksTheTurnWorkingInTheSameStep(t *testing.T) {
	fixture := newHarness(t, 30)
	fixture.loop.messages = []string{"Look at the build."}

	_, messages, _ := fixture.loop.take()

	state := fixture.loop.conversation()
	if !state.working || len(state.queued) != 0 || len(messages) != 1 {
		t.Fatalf("working = %v, queued = %q, taken = %q", state.working, state.queued, messages)
	}
}

func TestATurnThatOutlivesTheTimeLimitReportsAFailure(t *testing.T) {
	limit := turnTimeLimit
	turnTimeLimit = 20 * time.Millisecond
	t.Cleanup(func() { turnTimeLimit = limit })
	fixture := newHarness(t, 30)
	fixture.provider.release = make(chan struct{})

	_, result := fixture.completeTurn(pullRequestEvent(pullrequests.EventCIFailed, "acme/storefront#1: CI failed"))

	if result.Kind != eventFailed || !strings.Contains(result.Summary, "did not finish within") {
		t.Fatalf("result = %+v", result)
	}
	if !errors.Is(fixture.provider.endedBecause(), context.DeadlineExceeded) {
		t.Fatalf("the turn ended because of %v", fixture.provider.endedBecause())
	}
}

func TestQuittingDuringATurnCancelsItAndReportsNothing(t *testing.T) {
	fixture := newHarness(t, 30)
	fixture.provider.release = make(chan struct{})
	fixture.loop.sendMessage("check on storefront-1")
	fixture.nextPrompt()

	fixture.loop.shutdown()

	eventually(t, "the turn was not cancelled", func() bool { return fixture.provider.endedBecause() != nil })
	eventually(t, "the turn is still working", func() bool { return !fixture.loop.conversation().working })
	if !errors.Is(fixture.provider.endedBecause(), context.Canceled) {
		t.Fatalf("the turn ended because of %v", fixture.provider.endedBecause())
	}
	if kinds := fixture.events.kinds(); len(kinds) != 0 || len(fixture.loop.conversation().turns) != 0 {
		t.Fatalf("published %v, recorded %+v", kinds, fixture.loop.conversation().turns)
	}
}

// shutdownDuringLingeringTurn quits while a turn is running whose agent keeps running until the test
// lets it stop, and reports when shutdown returned.
func shutdownDuringLingeringTurn(t *testing.T) (fixture *harness, stopAgent func(), returned <-chan struct{}) {
	t.Helper()
	fixture = newHarness(t, 30)
	fixture.provider.release = make(chan struct{})
	lingering := make(chan struct{})
	fixture.provider.lingerAfterCancel = lingering
	var once sync.Once
	stopAgent = func() { once.Do(func() { close(lingering) }) }
	t.Cleanup(stopAgent)
	fixture.loop.sendMessage("check on storefront-1")
	fixture.nextPrompt()

	done := make(chan struct{})
	go func() {
		fixture.loop.shutdown()
		close(done)
	}()
	return fixture, stopAgent, done
}

func TestShutdownWaitsForTheRunningTurnToReturn(t *testing.T) {
	_, stopAgent, returned := shutdownDuringLingeringTurn(t)

	select {
	case <-returned:
		t.Fatal("shutdown returned while the turn was still running")
	case <-time.After(50 * time.Millisecond):
	}
	stopAgent()

	select {
	case <-returned:
	case <-time.After(5 * time.Second):
		t.Fatal("shutdown did not return after the turn did")
	}
}

func TestShutdownReturnsWithinTheGraceWhenTheTurnDoesNotReturn(t *testing.T) {
	grace := shutdownGrace
	shutdownGrace = 50 * time.Millisecond
	t.Cleanup(func() { shutdownGrace = grace })

	_, _, returned := shutdownDuringLingeringTurn(t)

	select {
	case <-returned:
	case <-time.After(5 * time.Second):
		t.Fatal("shutdown is still waiting for a turn that does not return")
	}
}

func TestQueueKeepsTheNewestEventsAndCountsTheDroppedOnes(t *testing.T) {
	fixture := newHarness(t, 30)
	fixture.loop.paused = true
	extra := 5
	var events []plugin.Event
	for index := 0; index < maxQueuedEvents+extra; index++ {
		events = append(events, replyEvent(fmt.Sprintf("reply number %d.", index)))
	}
	fixture.loop.receive(events)
	fixture.loop.sendMessage("a message that must survive")

	events, messages, dropped := fixture.loop.take()

	if len(events) != maxQueuedEvents || dropped != extra || events[0].Summary != "reply number 5." || events[len(events)-1].Summary != fmt.Sprintf("reply number %d.", maxQueuedEvents+extra-1) {
		t.Fatalf("kept %d events from %q to %q, dropped %d", len(events), events[0].Summary, events[len(events)-1].Summary, dropped)
	}
	if !slices.Equal(messages, []string{"a message that must survive"}) {
		t.Fatalf("messages = %q", messages)
	}
}

func TestPromptSaysHowManyEventsWereDroppedOnlyWhenSomeWere(t *testing.T) {
	fixture := newHarness(t, 30)
	events := []plugin.Event{replyEvent("a reply.")}

	withDropped := promptFor(fixture.start, events, nil, 5)
	withoutDropped := promptFor(fixture.start, events, nil, 0)

	if !strings.Contains(withDropped, "5 older events were dropped") {
		t.Fatalf("prompt = %q", withDropped)
	}
	if strings.Contains(withoutDropped, "were dropped") {
		t.Fatalf("prompt = %q", withoutDropped)
	}
}

func TestPromptGivesTheDateOfAnEventFromAnotherDayOnly(t *testing.T) {
	fixture := newHarness(t, 30)
	sameDay := replyEvent("a reply from today.")
	sameDay.Time = fixture.start.Add(-time.Minute)
	earlier := replyEvent("a reply from the day before.")
	earlier.Time = fixture.start.Add(-24 * time.Hour)

	prompt := promptFor(fixture.start, []plugin.Event{sameDay, earlier}, nil, 0)

	if expected := sameDay.Time.Local().Format("15:04:05") + " " + sameDay.Kind; !strings.Contains(prompt, "\n"+expected) {
		t.Fatalf("prompt lacks the time alone for the same-day event %q:\n%s", expected, prompt)
	}
	if expected := earlier.Time.Local().Format("2006-01-02 15:04:05") + " " + earlier.Kind; !strings.Contains(prompt, "\n"+expected) {
		t.Fatalf("prompt lacks the date for the earlier event %q:\n%s", expected, prompt)
	}
}
