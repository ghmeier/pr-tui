package watcher

import (
	"context"
	"flag"
	"fmt"
	"slices"
	"strings"
	"sync"
	"testing"
	"time"

	tea "github.com/charmbracelet/bubbletea"

	"github.com/ghmeier/pr-tui/internal/config/configtest"
	"github.com/ghmeier/pr-tui/internal/plugin"
	"github.com/ghmeier/pr-tui/internal/ui"
	"github.com/ghmeier/pr-tui/plugins/agentsessions"
	"github.com/ghmeier/pr-tui/plugins/pullrequests"
)

// fakeProvider answers every turn with a fixed reply or error and reports each prompt it was woken
// with. A turn waits for release when the test makes one.
type fakeProvider struct {
	mutex    sync.Mutex
	reply    string
	toolUses []ToolUse
	err      error
	settings ProviderSettings

	// prompts receives the prompt of every turn as it starts.
	prompts chan string
	// release, when set, holds each turn until the test sends on it or the turn's context ends.
	release chan struct{}
	// contextErr is why the last turn's context ended, when it did while the turn was held.
	contextErr error
	// lingerAfterCancel, when set, keeps a turn from returning after its context ends until the test
	// closes it, as an agent that takes time to stop does.
	lingerAfterCancel chan struct{}
}

func newFakeProvider() *fakeProvider {
	return &fakeProvider{reply: "Nothing to do", prompts: make(chan string, 16)}
}

func (provider *fakeProvider) Wake(ctx context.Context, prompt string) (Reply, error) {
	provider.prompts <- prompt
	if provider.release != nil {
		select {
		case <-provider.release:
		case <-ctx.Done():
			provider.mutex.Lock()
			defer provider.mutex.Unlock()
			provider.contextErr = ctx.Err()
			if provider.lingerAfterCancel != nil {
				<-provider.lingerAfterCancel
			}
			return Reply{}, ctx.Err()
		}
	}
	provider.mutex.Lock()
	defer provider.mutex.Unlock()
	return Reply{Text: provider.reply, ToolUses: provider.toolUses}, provider.err
}

func (provider *fakeProvider) endedBecause() error {
	provider.mutex.Lock()
	defer provider.mutex.Unlock()
	return provider.contextErr
}

func (provider *fakeProvider) setToolUses(toolUses ...ToolUse) {
	provider.mutex.Lock()
	defer provider.mutex.Unlock()
	provider.toolUses = toolUses
}

func (provider *fakeProvider) setOutcome(reply string, err error) {
	provider.mutex.Lock()
	defer provider.mutex.Unlock()
	provider.reply, provider.err = reply, err
}

// registerFake makes the provider selectable as "fake" for the length of the test and keeps the
// settings it was built with.
func registerFake(t *testing.T, provider *fakeProvider) {
	t.Helper()
	RegisterProvider("fake", func(settings ProviderSettings) (Provider, error) {
		provider.settings = settings
		return provider, nil
	})
	t.Cleanup(func() { providers.Unregister("fake") })
}

var reportedAt = time.Date(2026, 12, 4, 9, 30, 0, 0, time.UTC)

func pullRequestEvent(kind, summary string) plugin.Event {
	return plugin.Event{Board: pullrequests.BoardName, RowKey: summary, Kind: kind, Summary: summary, Time: reportedAt}
}

func replyEvent(summary string) plugin.Event {
	return plugin.Event{Board: "agent_sessions", Kind: agentsessions.EventSessionReply, Summary: summary, Time: reportedAt}
}

// publishedEvents collects what the loop publishes.
type publishedEvents struct {
	mutex  sync.Mutex
	all    []plugin.Event
	arrive chan plugin.Event
}

func (published *publishedEvents) publish(events ...plugin.Event) {
	published.mutex.Lock()
	published.all = append(published.all, events...)
	published.mutex.Unlock()
	for _, event := range events {
		published.arrive <- event
	}
}

func (published *publishedEvents) kinds() []string {
	published.mutex.Lock()
	defer published.mutex.Unlock()
	var kinds []string
	for _, event := range published.all {
		kinds = append(kinds, event.Kind)
	}
	return kinds
}

// harness runs a turn loop whose clock and waits the test controls: every wait lasts until the test
// calls tick, which ends the newest wait and moves the clock forward by its length. A wait that the
// loop replaced with a newer one never ends.
type harness struct {
	t        *testing.T
	loop     *turnLoop
	provider *fakeProvider
	events   *publishedEvents

	mutex   sync.Mutex
	start   time.Time
	current time.Time
	waits   []time.Duration
	pending *pendingWait
}

type pendingWait struct {
	duration time.Duration
	arrived  chan time.Time
}

func newHarness(t *testing.T, maxTurnsPerHour int) *harness {
	t.Helper()
	provider := newFakeProvider()
	events := &publishedEvents{arrive: make(chan plugin.Event, 64)}
	loop := newTurnLoop(provider, maxTurnsPerHour, slices.Clone(defaultIgnoredEvents), events.publish)
	start := time.Date(2026, 12, 4, 9, 0, 0, 0, time.UTC)
	fixture := &harness{t: t, loop: loop, provider: provider, events: events, start: start, current: start}
	loop.now = fixture.now
	loop.wait = fixture.wait
	t.Cleanup(func() { close(loop.stop) })
	return fixture
}

func (fixture *harness) now() time.Time {
	fixture.mutex.Lock()
	defer fixture.mutex.Unlock()
	return fixture.current
}

func (fixture *harness) wait(duration time.Duration) <-chan time.Time {
	fixture.mutex.Lock()
	defer fixture.mutex.Unlock()
	fixture.waits = append(fixture.waits, duration)
	fixture.pending = &pendingWait{duration: duration, arrived: make(chan time.Time, 1)}
	return fixture.pending.arrived
}

// tick ends the wait that the loop is in, or the next one it starts.
func (fixture *harness) tick() {
	fixture.t.Helper()
	eventually(fixture.t, "the loop never waited", func() bool {
		fixture.mutex.Lock()
		defer fixture.mutex.Unlock()
		pending := fixture.pending
		if pending == nil {
			return false
		}
		fixture.pending = nil
		fixture.current = fixture.current.Add(pending.duration)
		pending.arrived <- fixture.current
		return true
	})
}

// advance moves the clock without ending any wait.
func (fixture *harness) advance(duration time.Duration) {
	fixture.mutex.Lock()
	defer fixture.mutex.Unlock()
	fixture.current = fixture.current.Add(duration)
}

// awaitWaits blocks until the loop has asked for the given number of waits in all.
func (fixture *harness) awaitWaits(count int) {
	fixture.t.Helper()
	eventually(fixture.t, fmt.Sprintf("the loop did not ask for %d waits", count), func() bool {
		return len(fixture.requestedWaits()) >= count
	})
}

// eventually polls until the condition holds, and fails the test if it does not within a few seconds.
func eventually(t *testing.T, failure string, condition func() bool) {
	t.Helper()
	deadline := time.Now().Add(5 * time.Second)
	for !condition() {
		if time.Now().After(deadline) {
			t.Fatal(failure)
		}
		time.Sleep(time.Millisecond)
	}
}

func (fixture *harness) requestedWaits() []time.Duration {
	fixture.mutex.Lock()
	defer fixture.mutex.Unlock()
	return append([]time.Duration(nil), fixture.waits...)
}

// nextPrompt is the prompt of the next turn to start.
func (fixture *harness) nextPrompt() string {
	fixture.t.Helper()
	select {
	case prompt := <-fixture.provider.prompts:
		return prompt
	case <-time.After(5 * time.Second):
		fixture.t.Fatal("no turn started")
		return ""
	}
}

// nextPublished is the next event the loop publishes.
func (fixture *harness) nextPublished() plugin.Event {
	fixture.t.Helper()
	select {
	case event := <-fixture.events.arrive:
		return event
	case <-time.After(5 * time.Second):
		fixture.t.Fatal("nothing was published")
		return plugin.Event{}
	}
}

// completeTurn feeds the event, lets the settle time pass, and waits for the turn's result.
func (fixture *harness) completeTurn(event plugin.Event) (prompt string, result plugin.Event) {
	fixture.t.Helper()
	fixture.loop.receive([]plugin.Event{event})
	fixture.tick()
	prompt = fixture.nextPrompt()
	return prompt, fixture.nextPublished()
}

// publisherPlugin is a plugin that keeps its host, so that a test can publish events as a board would,
// and passes on the kinds of the events it sees, so that a test can wait for one.
type publisherPlugin struct {
	host *plugin.Host
	seen chan string
}

func (*publisherPlugin) Name() string { return "publisher" }

func (*publisherPlugin) Flags(*flag.FlagSet) {}

func (publisher *publisherPlugin) Setup(host *plugin.Host) error {
	publisher.host = host
	publisher.seen = make(chan string, 100)
	host.Subscribe(func(events []plugin.Event) tea.Cmd {
		for _, event := range events {
			select {
			case publisher.seen <- event.Kind:
			default:
			}
		}
		return nil
	})
	host.AddTool(plugin.Tool{Name: "ping", Description: "Does nothing.", Run: func(plugin.ToolCall) plugin.ToolResult {
		return plugin.ToolResult{Value: "pong"}
	}})
	host.AddBoard(plugin.Board{
		Name:    "items",
		Title:   "Items",
		Load:    func() ([]plugin.Row, error) { return nil, nil },
		Columns: []plugin.Column{{Header: "Item", Cell: func(plugin.Row, any) []ui.Segment { return nil }}},
	})
	return nil
}

func hostWithWatcher(t *testing.T, extra string, others ...plugin.Plugin) (*plugin.Host, error) {
	t.Helper()
	names := []string{"watcher"}
	for _, other := range others {
		names = append(names, other.Name())
	}
	quoted := make([]string, len(names))
	for index, name := range names {
		quoted[index] = fmt.Sprintf("%q", name)
	}
	text := "plugins = [" + strings.Join(quoted, ", ") + "]\n" + extra
	return plugin.NewHost("config.toml", configtest.Load(t, text), append(plugin.Registered(), others...))
}
