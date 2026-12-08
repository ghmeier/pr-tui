package workflows

import (
	"flag"
	"sync"
	"testing"

	tea "github.com/charmbracelet/bubbletea"

	"github.com/ghmeier/pr-tui/internal/config/configtest"
	"github.com/ghmeier/pr-tui/internal/plugin"
	"github.com/ghmeier/pr-tui/internal/plugin/plugintest"
)

// eventRecorder is a plugin that keeps the events it sees.
type eventRecorder struct {
	mutex  sync.Mutex
	events []plugin.Event
}

func (*eventRecorder) Name() string { return "recorder" }

func (*eventRecorder) Flags(*flag.FlagSet) {}

func (recorder *eventRecorder) Setup(host *plugin.Host) error {
	host.Subscribe(func(events []plugin.Event) tea.Cmd {
		recorder.mutex.Lock()
		defer recorder.mutex.Unlock()
		recorder.events = append(recorder.events, events...)
		return nil
	})
	return nil
}

// take returns the events seen since the last call.
func (recorder *eventRecorder) take() []plugin.Event {
	recorder.mutex.Lock()
	defer recorder.mutex.Unlock()
	events := recorder.events
	recorder.events = nil
	return events
}

// modelWithRecorder starts the sections over the provider, with every board loaded once so that
// the baseline is set.
func modelWithRecorder(t *testing.T, provider *fakeProvider, sections string) (*plugin.Model, *eventRecorder) {
	t.Helper()
	registerTestProvider(t, "fake", func() (Provider, error) { return provider, nil })
	recorder := &eventRecorder{}
	text := "plugins = [\"workflows\", \"recorder\"]\n[workflows]\nprovider = \"fake\"\n" + bothRepositories + "\n" + sections
	host, err := plugin.NewHost("config.toml", configtest.Load(t, text), []plugin.Plugin{&workflowsPlugin{}, recorder})
	if err != nil {
		t.Fatal(err)
	}
	model := host.Model()
	plugintest.Resize(t, model, 160, 40)
	plugintest.Start(t, model)
	return model, recorder
}

// refresh reloads the focused section.
func refresh(t *testing.T, model *plugin.Model) {
	t.Helper()
	plugintest.Press(t, model, "r")
}

// changeRun replaces the run with the same URL wherever the provider lists it.
func (fake *fakeProvider) changeRun(url string, change func(run *Run)) {
	fake.mutex.Lock()
	defer fake.mutex.Unlock()
	for repository := range fake.runs {
		for index := range fake.runs[repository] {
			if fake.runs[repository][index].URL == url {
				change(&fake.runs[repository][index])
			}
		}
	}
	for key, run := range fake.latestRuns {
		if run.URL == url {
			change(&run)
			fake.latestRuns[key] = run
		}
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
	_, recorder := modelWithRecorder(t, newFakeProvider(), deploysSection)

	if events := recorder.take(); len(events) != 0 {
		t.Fatalf("the first load reported %v", events)
	}
}

func TestRunsSectionReportsARunThatAppearsRunningAsStartedWithItsActor(t *testing.T) {
	provider := newFakeProvider()
	model, recorder := modelWithRecorder(t, provider, deploysSection)
	started := Run{
		Repository: storefrontRepository, ID: 103, URL: "https://example.test/storefront/runs/103", Workflow: "Deploy",
		WorkflowFile: "deploy.yaml", Title: "Ship the wishlist", Branch: "wishlist", Trigger: TriggerManual, Status: RunStatusRunning,
		Actor: "operator", CreatedAt: at(13, 0), StartedAt: at(13, 0),
	}
	provider.mutex.Lock()
	provider.runs[storefrontRepository] = append(provider.runs[storefrontRepository], started)
	provider.mutex.Unlock()

	refresh(t, model)

	events := recorder.take()
	if len(events) != 1 {
		t.Fatalf("expected one event, got %v", events)
	}
	event := events[0]
	if event.Kind != EventRunStarted || event.Actor != started.Actor || event.Detail != started.URL || event.RowKey != started.URL {
		t.Errorf("unexpected event %+v", event)
	}
	if want := "storefront Deploy: started on wishlist (Ship the wishlist)"; event.Summary != want {
		t.Errorf("summary = %q, want %q", event.Summary, want)
	}
	if want := boardName("Deploys"); event.Board != want {
		t.Errorf("board = %q, want %q", event.Board, want)
	}
}

func TestRunsSectionReportsARunThatFinishesFailedAsFailed(t *testing.T) {
	provider := newFakeProvider()
	model, recorder := modelWithRecorder(t, provider, deploysSection)
	running := provider.runs[storefrontRepository][1]
	provider.changeRun(running.URL, func(run *Run) { run.Status = RunStatusFailed })

	refresh(t, model)

	events := recorder.take()
	if len(events) != 1 {
		t.Fatalf("expected one event, got %v", events)
	}
	if events[0].Kind != EventRunFailed || events[0].RowKey != running.URL {
		t.Errorf("unexpected event %+v", events[0])
	}

	refresh(t, model)

	if again := recorder.take(); len(again) != 0 {
		t.Errorf("a refresh with no change reported %v", again)
	}
}

func TestWorkflowsSectionReportsANewLastRunAsStartedAndThenItsOutcome(t *testing.T) {
	provider := newFakeProvider()
	model, recorder := modelWithRecorder(t, provider, allWorkflowsSection)
	deploy := provider.workflows[storefrontRepository][0]
	next := Run{
		Repository: storefrontRepository, ID: 103, URL: "https://example.test/storefront/runs/103", Workflow: "Deploy",
		WorkflowFile: "deploy.yaml", Title: "Ship the wishlist", Branch: "main", Trigger: TriggerManual, Status: RunStatusRunning,
		Actor: "operator", CreatedAt: at(13, 0), StartedAt: at(13, 0),
	}
	provider.mutex.Lock()
	provider.latestRuns[latestRunKey(deploy)] = next
	provider.mutex.Unlock()

	refresh(t, model)

	started := eventOf(t, recorder.take(), EventRunStarted)
	if started.Actor != next.Actor || started.RowKey != (WorkflowRow{Workflow: deploy}).Key() || started.Board != boardName("All") {
		t.Errorf("unexpected event %+v", started)
	}

	provider.changeRun(next.URL, func(run *Run) { run.Status = RunStatusSucceeded })
	refresh(t, model)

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
