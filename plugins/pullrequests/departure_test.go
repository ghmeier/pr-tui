package pullrequests

import (
	"errors"
	"flag"
	"slices"
	"testing"
	"time"

	tea "github.com/charmbracelet/bubbletea"

	"github.com/ghmeier/pr-tui/internal/plugin"
	"github.com/ghmeier/pr-tui/internal/plugin/plugintest"
)

// eventRecorder is a plugin that keeps the kinds and rows of the events it sees.
type eventRecorder struct {
	events chan plugin.Event
}

func (*eventRecorder) Name() string { return "recorder" }

func (*eventRecorder) Flags(*flag.FlagSet) {}

func (recorder *eventRecorder) Setup(host *plugin.Host) error {
	recorder.events = make(chan plugin.Event, 100)
	host.Subscribe(func(events []plugin.Event) tea.Cmd {
		for _, event := range events {
			recorder.events <- event
		}
		return nil
	})
	return nil
}

// refreshUntilLeft closes the pull request on the provider and refreshes the board until it
// reports that the pull request left, because the board only notices a departure once its first load
// has finished. It returns every event seen up to then.
func (recorder *eventRecorder) refreshUntilLeft(t *testing.T, program *tea.Program, pr PullRequest) []plugin.Event {
	t.Helper()
	var seen []plugin.Event
	deadline := time.After(5 * time.Second)
	for {
		program.Send(keyMessage("r"))
		select {
		case event := <-recorder.events:
			seen = append(seen, event)
			if event.Kind == EventLeft && event.RowKey == (Row{PullRequest: pr}).Key() {
				return seen
			}
		case <-time.After(20 * time.Millisecond):
		case <-deadline:
			t.Fatalf("the pull request never left the board; saw %v", eventKinds(seen))
		}
	}
}

// eventOfKind waits for an event of the kind.
func (recorder *eventRecorder) eventOfKind(t *testing.T, kind string) plugin.Event {
	t.Helper()
	deadline := time.After(5 * time.Second)
	for {
		select {
		case event := <-recorder.events:
			if event.Kind == kind {
				return event
			}
		case <-deadline:
			t.Fatalf("no %s event", kind)
		}
	}
}

// runningDepartureBoard runs the board once it shows its first load, which is the baseline that a
// pull request later leaves.
func runningDepartureBoard(t *testing.T, provider *fakeProvider) (*tea.Program, *eventRecorder) {
	t.Helper()
	recorder := &eventRecorder{}
	host, err := newSetup(provider).alongside(recorder).host(t)
	if err != nil {
		t.Fatal(err)
	}
	observed := plugintest.Observe(host.Model())
	program := plugintest.RunProgram(t, observed)
	program.Send(tea.WindowSizeMsg{Width: 200, Height: 30})
	observed.WaitForScreen(t, provider.pullRequest(1).Title)
	return program, recorder
}

func TestPullRequestThatLeftAndWasMergedIsReportedAsMergedWithItsRow(t *testing.T) {
	provider := newFakeProvider()
	leaving := provider.pullRequest(1)
	program, recorder := runningDepartureBoard(t, provider)
	provider.close(leaving, true)
	recorder.refreshUntilLeft(t, program, leaving)

	event := recorder.eventOfKind(t, EventMerged)

	row, isRow := event.Row.(Row)
	if !isRow || row.PullRequest.URL != leaving.URL || !row.PullRequest.Merged {
		t.Fatalf("row = %+v", event.Row)
	}
	if event.RowKey != row.Key() || event.Board != BoardName || event.Summary != leaving.Label()+": merged" {
		t.Fatalf("event = %+v", event)
	}
}

func TestPullRequestThatLeftWithoutMergingIsReportedAsClosed(t *testing.T) {
	provider := newFakeProvider()
	leaving := provider.pullRequest(1)
	program, recorder := runningDepartureBoard(t, provider)
	provider.close(leaving, false)
	seen := recorder.refreshUntilLeft(t, program, leaving)

	event := recorder.eventOfKind(t, EventClosed)

	if event.Summary != leaving.Label()+": closed" || slices.Contains(eventKinds(seen), EventMerged) {
		t.Fatalf("event = %+v, seen before = %v", event, eventKinds(seen))
	}
}

func TestPullRequestThatLeftIsNotReportedAsMergedOrClosedWhenTheLookupFails(t *testing.T) {
	provider := newFakeProvider()
	leaving := provider.pullRequest(1)
	program, recorder := runningDepartureBoard(t, provider)
	provider.close(leaving, true)
	provider.fail("PullRequest", errors.New("the lookup failed"))
	recorder.refreshUntilLeft(t, program, leaving)
	for {
		if _, reloaded := provider.loads(); slices.Contains(reloaded, leaving.URL) {
			break
		}
		time.Sleep(5 * time.Millisecond)
	}

	select {
	case event := <-recorder.events:
		t.Fatalf("an event was reported: %+v", event)
	case <-time.After(100 * time.Millisecond):
	}
}
