package workflows

import (
	"testing"

	"github.com/ghmeier/pr-tui/internal/plugin"
	"github.com/ghmeier/pr-tui/internal/plugin/plugintest"
)

// newWishlistRun is a manual deploy of the storefront that is running, which no fixture run is.
func newWishlistRun(branch string) Run {
	return Run{
		Repository: storefrontRepository, ID: 103, URL: "https://example.test/storefront/runs/103", Workflow: "Deploy",
		WorkflowFile: "deploy.yaml", Title: "Ship the wishlist", Branch: branch, Trigger: TriggerManual, Status: RunStatusRunning,
		Actor: "operator", CreatedAt: at(13, 0), StartedAt: at(13, 0),
	}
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

func TestRunsSectionReportsNothingOnItsFirstLoad(t *testing.T) {
	recorder := &eventRecorder{}
	startedModel(t, newFakeProvider(), deploysSection, recorder)

	if events := recorder.take(); len(events) != 0 {
		t.Fatalf("the first load reported %v", events)
	}
}

func TestRunsSectionReportsARunThatAppearsRunningAsStartedWithItsActor(t *testing.T) {
	provider := newFakeProvider()
	recorder := &eventRecorder{}
	model := startedModel(t, provider, deploysSection, recorder)
	started := newWishlistRun("wishlist")
	provider.mutex.Lock()
	provider.runs[storefrontRepository] = append(provider.runs[storefrontRepository], started)
	provider.mutex.Unlock()

	plugintest.Press(t, model, "r")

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
	if want := boardName("Deploys"); event.Board != want {
		t.Errorf("board = %q, want %q", event.Board, want)
	}
}

func TestRunsSectionReportsARunThatFinishesFailedAsFailed(t *testing.T) {
	provider := newFakeProvider()
	recorder := &eventRecorder{}
	model := startedModel(t, provider, deploysSection, recorder)
	running := provider.runs[storefrontRepository][1]
	provider.changeRun(running.URL, func(run *Run) { run.Status = RunStatusFailed })

	plugintest.Press(t, model, "r")

	events := recorder.take()
	if len(events) != 1 {
		t.Fatalf("expected one event, got %v", events)
	}
	if events[0].Kind != EventRunFailed || events[0].RowKey != running.URL {
		t.Errorf("unexpected event %+v", events[0])
	}

	plugintest.Press(t, model, "r")

	if again := recorder.take(); len(again) != 0 {
		t.Errorf("a refresh with no change reported %v", again)
	}
}

func TestWorkflowsSectionReportsANewLastRunAsStartedAndThenItsOutcome(t *testing.T) {
	provider := newFakeProvider()
	recorder := &eventRecorder{}
	model := startedModel(t, provider, allWorkflowsSection, recorder)
	deploy := provider.workflows[storefrontRepository][0]
	next := newWishlistRun("main")
	provider.mutex.Lock()
	provider.latestRuns[latestRunKey(deploy)] = next
	provider.mutex.Unlock()

	plugintest.Press(t, model, "r")

	started := eventOf(t, recorder.take(), EventRunStarted)
	if started.Actor != next.Actor || started.RowKey != (WorkflowRow{Workflow: deploy}).Key() || started.Board != boardName("All") {
		t.Errorf("unexpected event %+v", started)
	}

	provider.changeRun(next.URL, func(run *Run) { run.Status = RunStatusSucceeded })
	plugintest.Press(t, model, "r")

	events := recorder.take()
	if len(events) != 1 || events[0].Kind != EventRunSucceeded {
		t.Fatalf("expected one succeeded event, got %v", events)
	}
}

func TestRunChangesReportsAFinishedRunThatIsNewAsItsOutcomeOnly(t *testing.T) {
	row := RunRow{Run: Run{URL: "https://example.test/runs/1"}}
	finished := Run{URL: row.Run.URL, Status: RunStatusCancelled}

	events := runChanges("board", row, nil, finished)

	if len(events) != 1 || events[0].Kind != EventRunCancelled {
		t.Fatalf("expected only a cancelled event, got %v", events)
	}
}

func TestRunChangesReportsARerunOfAFinishedRunAsStarted(t *testing.T) {
	row := RunRow{}
	before := Run{URL: "https://example.test/runs/1", Status: RunStatusFailed}
	after := before
	after.Status = RunStatusQueued

	events := runChanges("board", row, &before, after)

	if len(events) != 1 || events[0].Kind != EventRunStarted {
		t.Fatalf("expected a started event, got %v", events)
	}
}

func TestRunChangesReportsNothingForASkippedRun(t *testing.T) {
	before := Run{URL: "https://example.test/runs/1", Status: RunStatusQueued}
	after := before
	after.Status = RunStatusSkipped

	if events := runChanges("board", RunRow{}, &before, after); len(events) != 0 {
		t.Fatalf("a skipped run reported %v", events)
	}
}
