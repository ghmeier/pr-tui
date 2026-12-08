package workflows

import (
	"errors"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/ghmeier/pr-tui/internal/plugin"
	"github.com/ghmeier/pr-tui/internal/plugin/plugintest"
)

// newWishlistRun is a manual deploy of the storefront that is running, which no fixture run is.
// It started just now, because the host drops events about things that happened before it
// began to watch.
func newWishlistRun(branch string) Run {
	now := time.Now()
	return Run{
		Repository: storefrontRepository, ID: 103, Attempt: 1, URL: "https://example.test/storefront/runs/103", Workflow: "Deploy",
		WorkflowFile: "deploy.yaml", Title: "Ship the wishlist", Branch: branch, Trigger: TriggerManual, Status: RunStatusRunning,
		Actor: "operator", CreatedAt: now, StartedAt: now, UpdatedAt: now,
	}
}

// startedFeed starts a host over the sections with a recorder of its events, and returns a function
// that polls the feed of runs. The runs that the provider lists when it returns are the baseline,
// which reports nothing.
func startedFeed(t *testing.T, provider *fakeProvider, sections string) (poll func(), recorder *eventRecorder) {
	t.Helper()
	recorder = &eventRecorder{}
	host, err := hostFor(t, provider, sections, recorder)
	if err != nil {
		t.Fatal(err)
	}
	model := host.Model()
	plugintest.Resize(t, model, 160, 40)
	plugintest.Start(t, model)
	poll = func() { plugintest.Settle(t, model, host.PollFeed(pluginName)) }
	poll()
	recorder.take()
	return poll, recorder
}

func eventOf(t *testing.T, events []plugin.Event, kind string) plugin.Event {
	t.Helper()
	for _, event := range events {
		if event.Kind == kind {
			return event
		}
	}
	t.Fatalf("no %s event among %v", kind, events)
	return plugin.Event{}
}

func TestRunsFeedReportsNothingForTheRunsListedWhenItStarts(t *testing.T) {
	recorder := &eventRecorder{}
	startedModel(t, newFakeProvider(), deploysSection, recorder)

	if events := recorder.take(); len(events) != 0 {
		t.Fatalf("the first poll reported %v", events)
	}
}

func TestRunsFeedReportsARunThatAppearsRunningAsStartedWithItsActor(t *testing.T) {
	provider := newFakeProvider()
	poll, recorder := startedFeed(t, provider, deploysSection)
	started := newWishlistRun("wishlist")
	provider.addRun(started)

	poll()

	events := recorder.take()
	if len(events) != 1 {
		t.Fatalf("expected one event, got %v", events)
	}
	event := events[0]
	if event.Kind != EventRunStarted || event.Actor != started.Actor || event.Detail != started.URL || event.RowKey != started.URL {
		t.Errorf("unexpected event %+v", event)
	}
	if want := started.Repository.Name + " " + started.Workflow + ": started on " + started.Branch + " (" + started.Title + ")"; event.Summary != want {
		t.Errorf("summary = %q, want %q", event.Summary, want)
	}
	if event.Board != pluginName {
		t.Errorf("board = %q, want %q", event.Board, pluginName)
	}
}

func TestRunsFeedReportsTheFinishOfARunThatNoLongerMatchesTheSectionsStatusFilter(t *testing.T) {
	provider := newFakeProvider()
	running := provider.runs[storefrontRepository][1]
	poll, recorder := startedFeed(t, provider, runsWithStatus(RunStatusRunning.name()))
	provider.changeRun(running.URL, func(run *Run) {
		run.Status = RunStatusSucceeded
		run.UpdatedAt = time.Now()
	})

	poll()

	finished := eventOf(t, recorder.take(), EventRunSucceeded)
	if finished.RowKey != running.URL {
		t.Errorf("unexpected event %+v", finished)
	}
}

func TestRunsFeedReportsARunThatIsFinishedWhenFirstSeenOnlyByHowItEnded(t *testing.T) {
	provider := newFakeProvider()
	poll, recorder := startedFeed(t, provider, deploysSection)
	finished := newWishlistRun("main")
	finished.Status = RunStatusCancelled
	provider.addRun(finished)

	poll()

	events := recorder.take()
	if len(events) != 1 || events[0].Kind != EventRunCancelled {
		t.Fatalf("expected only a cancelled event, got %v", events)
	}
}

func TestRunsFeedReportsARunOnceWhenTwoSectionsCoverIt(t *testing.T) {
	provider := newFakeProvider()
	poll, recorder := startedFeed(t, provider, deploysSection+runsWithStatus(RunStatusRunning.name()))
	provider.addRun(newWishlistRun("main"))

	poll()

	if events := recorder.take(); len(events) != 1 || events[0].Kind != EventRunStarted {
		t.Fatalf("expected one started event, got %v", events)
	}
}

func TestRunsFeedReportsARerunAsStartedAgain(t *testing.T) {
	provider := newFakeProvider()
	first := newWishlistRun("main")
	provider.addRun(first)
	poll, recorder := startedFeed(t, provider, deploysSection)
	provider.changeRun(first.URL, func(run *Run) { run.Attempt = first.Attempt + 1 })

	poll()

	started := eventOf(t, recorder.take(), EventRunStarted)
	if attempt := started.Row.(RunRow).Run.Attempt; attempt != first.Attempt+1 {
		t.Errorf("the event is about attempt %d, expected %d", attempt, first.Attempt+1)
	}
}

func TestRunsFeedReportsNothingForARunNoSectionCovers(t *testing.T) {
	provider := newFakeProvider()
	poll, recorder := startedFeed(t, provider, deploysSection)
	uncovered := newWishlistRun("main")
	uncovered.Workflow, uncovered.WorkflowFile = "Checks", "checks.yml"
	provider.addRun(uncovered)

	poll()

	if events := recorder.take(); len(events) != 0 {
		t.Fatalf("a run of a workflow no section lists reported %v", events)
	}
}

// pollOfSections is the poll of the feed over sections that list every run of both repositories.
func pollOfSections(t *testing.T, provider *fakeProvider) func() ([]plugin.Event, error) {
	t.Helper()
	feed, reported := runFeed(provider, []section{{kind: sectionKindRuns, repositories: []Repository{storefrontRepository, billingRepository}}})
	if !reported {
		t.Fatal("no feed for a runs section")
	}
	return feed.Poll
}

func TestRunsFeedDeliversEachRepositorysEventsOldestFirstInTheOrderOfTheRepositories(t *testing.T) {
	provider := newFakeProvider()
	var expected []string
	for _, repository := range []Repository{storefrontRepository, billingRepository} {
		for _, run := range slices.Backward(provider.runs[repository]) {
			expected = append(expected, run.URL)
		}
	}

	events, err := pollOfSections(t, provider)()

	var delivered []string
	for _, event := range events {
		delivered = append(delivered, event.RowKey)
	}
	if err != nil || !slices.Equal(delivered, expected) {
		t.Fatalf("delivered %v, expected %v, error = %v", delivered, expected, err)
	}
}

func TestRunsFeedKeepsTheEventsOfRepositoriesThatListedAndNamesTheOneThatFailed(t *testing.T) {
	provider := newFakeProvider()
	provider.fail("Runs"+billingRepository.Name, errorForTests)

	events, err := pollOfSections(t, provider)()

	if len(events) != len(provider.runs[storefrontRepository]) {
		t.Errorf("expected the events of the storefront alone, got %v", events)
	}
	if !errors.Is(err, errorForTests) || !strings.Contains(err.Error(), billingRepository.FullName()) || strings.Contains(err.Error(), storefrontRepository.FullName()) {
		t.Errorf("error = %v", err)
	}
}
