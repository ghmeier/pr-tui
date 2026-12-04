package watcher

import (
	"flag"
	"fmt"
	"strings"
	"sync"
	"testing"
	"time"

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
	err      error
	settings ProviderSettings

	// prompts receives the prompt of every turn as it starts.
	prompts chan string
	// release, when set, holds each turn until the test sends on it.
	release chan struct{}
}

func newFakeProvider() *fakeProvider {
	return &fakeProvider{reply: "Nothing to do", prompts: make(chan string, 16)}
}

func (provider *fakeProvider) Wake(prompt string) (string, error) {
	provider.prompts <- prompt
	if provider.release != nil {
		<-provider.release
	}
	provider.mutex.Lock()
	defer provider.mutex.Unlock()
	return provider.reply, provider.err
}

func (provider *fakeProvider) setOutcome(reply string, err error) {
	provider.mutex.Lock()
	defer provider.mutex.Unlock()
	provider.reply, provider.err = reply, err
}

// registerTestProvider makes a provider selectable under the name for the length of the test.
func registerTestProvider(t *testing.T, name string, factory ProviderFactory) {
	t.Helper()
	RegisterProvider(name, factory)
	t.Cleanup(func() { delete(providerFactories, name) })
}

// registerFake makes the provider selectable as "fake" and keeps the settings it was built with.
func registerFake(t *testing.T, provider *fakeProvider) {
	t.Helper()
	registerTestProvider(t, "fake", func(settings ProviderSettings) (Provider, error) {
		provider.settings = settings
		return provider, nil
	})
}

var reportedAt = time.Date(2026, 12, 4, 9, 30, 0, 0, time.UTC)

func pullRequestEvent(kind, summary string) plugin.Event {
	return plugin.Event{Board: pullrequests.BoardName, RowKey: summary, Kind: kind, Summary: summary, Time: reportedAt}
}

func replyEvent(summary string) plugin.Event {
	return plugin.Event{Board: "agent_sessions", Kind: agentsessions.ReplyKind, Summary: summary, Time: reportedAt}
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
// calls tick, which also moves the clock forward by the length of the wait.
type harness struct {
	t        *testing.T
	loop     *turnLoop
	provider *fakeProvider
	events   *publishedEvents

	mutex   sync.Mutex
	start   time.Time
	current time.Time
	waits   []time.Duration
	ticks   chan struct{}
}

func newHarness(t *testing.T, maxTurnsPerHour int) *harness {
	t.Helper()
	provider := newFakeProvider()
	events := &publishedEvents{arrive: make(chan plugin.Event, 64)}
	loop := newTurnLoop(provider, maxTurnsPerHour, events.publish)
	start := time.Date(2026, 12, 4, 9, 0, 0, 0, time.UTC)
	h := &harness{t: t, loop: loop, provider: provider, events: events, start: start, current: start, ticks: make(chan struct{})}
	loop.now = h.now
	loop.wait = h.wait
	t.Cleanup(func() { close(loop.stop) })
	return h
}

func (h *harness) now() time.Time {
	h.mutex.Lock()
	defer h.mutex.Unlock()
	return h.current
}

func (h *harness) wait(duration time.Duration) <-chan time.Time {
	h.mutex.Lock()
	h.waits = append(h.waits, duration)
	h.mutex.Unlock()
	arrived := make(chan time.Time, 1)
	go func() {
		select {
		case <-h.ticks:
			h.mutex.Lock()
			h.current = h.current.Add(duration)
			now := h.current
			h.mutex.Unlock()
			arrived <- now
		case <-h.loop.stop:
		}
	}()
	return arrived
}

// tick ends the wait that the loop is in, or the next one it starts.
func (h *harness) tick() {
	h.t.Helper()
	select {
	case h.ticks <- struct{}{}:
	case <-time.After(5 * time.Second):
		h.t.Fatal("the loop never waited")
	}
}

func (h *harness) requestedWaits() []time.Duration {
	h.mutex.Lock()
	defer h.mutex.Unlock()
	return append([]time.Duration(nil), h.waits...)
}

// nextPrompt is the prompt of the next turn to start.
func (h *harness) nextPrompt() string {
	h.t.Helper()
	select {
	case prompt := <-h.provider.prompts:
		return prompt
	case <-time.After(5 * time.Second):
		h.t.Fatal("no turn started")
		return ""
	}
}

// nextPublished is the next event the loop publishes.
func (h *harness) nextPublished() plugin.Event {
	h.t.Helper()
	select {
	case event := <-h.events.arrive:
		return event
	case <-time.After(5 * time.Second):
		h.t.Fatal("nothing was published")
		return plugin.Event{}
	}
}

// completeTurn feeds the event, lets the settle time pass, and waits for the turn's result.
func (h *harness) completeTurn(event plugin.Event) (prompt string, result plugin.Event) {
	h.t.Helper()
	h.loop.receive([]plugin.Event{event})
	h.tick()
	prompt = h.nextPrompt()
	return prompt, h.nextPublished()
}

// publisherPlugin is a plugin that keeps its host, so that a test can publish events as a board would.
type publisherPlugin struct{ host *plugin.Host }

func (*publisherPlugin) Name() string { return "publisher" }

func (*publisherPlugin) Flags(*flag.FlagSet) {}

func (publisher *publisherPlugin) Setup(host *plugin.Host) error {
	publisher.host = host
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
