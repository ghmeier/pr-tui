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

type fakeProvider struct {
	mutex    sync.Mutex
	reply    string
	toolUses []ToolUse
	err      error
	settings ProviderSettings

	prompts           chan string
	release           chan struct{}
	contextErr        error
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

func (fixture *harness) advance(duration time.Duration) {
	fixture.mutex.Lock()
	defer fixture.mutex.Unlock()
	fixture.current = fixture.current.Add(duration)
}

func (fixture *harness) awaitWaits(count int) {
	fixture.t.Helper()
	eventually(fixture.t, fmt.Sprintf("the loop did not ask for %d waits", count), func() bool {
		return len(fixture.requestedWaits()) >= count
	})
}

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

func (fixture *harness) completeTurn(event plugin.Event) (prompt string, result plugin.Event) {
	fixture.t.Helper()
	fixture.loop.receive([]plugin.Event{event})
	fixture.tick()
	prompt = fixture.nextPrompt()
	return prompt, fixture.nextPublished()
}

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
