package watcher

import (
	"errors"
	"strings"
	"testing"
	"time"

	"github.com/ghmeier/pr-tui/internal/plugin"
	"github.com/ghmeier/pr-tui/plugins/pullrequests"
)

func TestEventsOfInterestWakeOneTurnAfterSettlingWithTheWholeBatchInOnePrompt(t *testing.T) {
	h := newHarness(t, 30)
	failed := pullRequestEvent(pullrequests.EventCIFailed, "acme/storefront#1: CI failed")
	failed.Detail = "first line of detail\nsecond line of detail"
	conflict := pullRequestEvent(pullrequests.EventConflict, "acme/storefront#2: has merge conflicts")
	reply := replyEvent("storefront-1: Fixed the test.")

	h.loop.receive([]plugin.Event{failed, conflict})
	h.loop.receive([]plugin.Event{reply})
	select {
	case prompt := <-h.provider.prompts:
		t.Fatalf("a turn started before the settle time: %q", prompt)
	default:
	}
	h.tick()
	prompt := h.nextPrompt()
	h.nextPublished()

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
	if waits := h.requestedWaits(); len(waits) != 1 || waits[0] != h.loop.settle {
		t.Fatalf("waits = %v, settle = %v", waits, h.loop.settle)
	}
	select {
	case second := <-h.provider.prompts:
		t.Fatalf("a second turn started: %q", second)
	default:
	}
}

func TestEventsThatAreNotOfInterestNeverWakeTheWatcher(t *testing.T) {
	h := newHarness(t, 30)

	h.loop.receive([]plugin.Event{
		pullRequestEvent(pullrequests.EventOpened, "acme/storefront#3: opened"),
		{Board: pluginName, Kind: EventTurn, Summary: "Nothing to do"},
		{Board: "workflows", Kind: "run_failed", Summary: "Deploy failed"},
	})

	if h.loop.hasQueued() || len(h.requestedWaits()) != 0 {
		t.Fatalf("queued = %v, waits = %v", h.loop.queued, h.requestedWaits())
	}
}

func TestEventsDuringATurnWaitForTheNextTurn(t *testing.T) {
	h := newHarness(t, 30)
	h.provider.release = make(chan struct{})
	first := pullRequestEvent(pullrequests.EventCIFailed, "acme/storefront#1: CI failed")
	second := pullRequestEvent(pullrequests.EventChangesRequested, "acme/storefront#2: changes requested")

	h.loop.receive([]plugin.Event{first})
	h.tick()
	firstPrompt := h.nextPrompt()
	h.loop.receive([]plugin.Event{second})
	h.provider.release <- struct{}{}
	h.nextPublished()
	h.tick()
	secondPrompt := h.nextPrompt()
	h.provider.release <- struct{}{}

	if !strings.Contains(firstPrompt, first.Summary) || strings.Contains(firstPrompt, second.Summary) {
		t.Fatalf("first prompt = %q", firstPrompt)
	}
	if !strings.Contains(secondPrompt, second.Summary) || strings.Contains(secondPrompt, first.Summary) {
		t.Fatalf("second prompt = %q", secondPrompt)
	}
}

func TestHourlyCapPausesTurnsOnceAndTheyResumeWhenTheWindowAllows(t *testing.T) {
	h := newHarness(t, 2)
	for _, summary := range []string{"acme/storefront#1: CI failed", "acme/storefront#2: CI failed"} {
		_, result := h.completeTurn(pullRequestEvent(pullrequests.EventCIFailed, summary))
		if result.Kind != EventTurn {
			t.Fatalf("result = %+v", result)
		}
	}
	third := pullRequestEvent(pullrequests.EventCIFailed, "acme/storefront#3: CI failed")
	fourth := pullRequestEvent(pullrequests.EventConflict, "acme/storefront#4: has merge conflicts")

	h.loop.receive([]plugin.Event{third})
	h.tick()
	paused := h.nextPublished()
	h.loop.receive([]plugin.Event{fourth})
	select {
	case prompt := <-h.provider.prompts:
		t.Fatalf("a turn started over the cap: %q", prompt)
	default:
	}
	h.tick()
	prompt := h.nextPrompt()
	h.nextPublished()

	if paused.Kind != EventPaused || paused.Board != pluginName {
		t.Fatalf("paused = %+v", paused)
	}
	expectedResume := h.start.Add(h.loop.settle + time.Hour).Local().Format("15:04:05")
	if !strings.Contains(paused.Summary, expectedResume) {
		t.Fatalf("summary %q does not say when turns resume (%s)", paused.Summary, expectedResume)
	}
	if !strings.Contains(prompt, third.Summary) || !strings.Contains(prompt, fourth.Summary) {
		t.Fatalf("prompt after the pause = %q", prompt)
	}
	if pauses := strings.Count(strings.Join(h.events.kinds(), " "), EventPaused); pauses != 1 {
		t.Fatalf("published kinds = %v", h.events.kinds())
	}
}

func TestTurnsUnderTheCapPublishNoPause(t *testing.T) {
	h := newHarness(t, 2)

	h.completeTurn(pullRequestEvent(pullrequests.EventCIFailed, "acme/storefront#1: CI failed"))
	h.completeTurn(pullRequestEvent(pullrequests.EventCIFailed, "acme/storefront#2: CI failed"))

	if kinds := h.events.kinds(); len(kinds) != 2 || kinds[0] != EventTurn || kinds[1] != EventTurn {
		t.Fatalf("published kinds = %v", kinds)
	}
}

func TestSuccessfulTurnPublishesTheFirstLineOfTheReplyAndKeepsAllOfIt(t *testing.T) {
	h := newHarness(t, 30)
	h.provider.setOutcome("Messaged storefront-1 about the failure.\nIt should look at the sign-in test.\n", nil)

	_, result := h.completeTurn(pullRequestEvent(pullrequests.EventCIFailed, "acme/storefront#1: CI failed"))

	if result.Board != pluginName || result.Kind != EventTurn || result.Summary != "Messaged storefront-1 about the failure." ||
		result.Detail != "Messaged storefront-1 about the failure.\nIt should look at the sign-in test." {
		t.Fatalf("result = %+v", result)
	}
}

func TestFailedTurnPublishesTheError(t *testing.T) {
	h := newHarness(t, 30)
	h.provider.setOutcome("", errors.New("claude is not logged in"))

	_, result := h.completeTurn(pullRequestEvent(pullrequests.EventCIFailed, "acme/storefront#1: CI failed"))

	if result.Board != pluginName || result.Kind != EventFailed || !strings.Contains(result.Summary, "claude is not logged in") ||
		result.Detail != "claude is not logged in" {
		t.Fatalf("result = %+v", result)
	}
}
