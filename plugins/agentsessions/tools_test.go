package agentsessions

import (
	"encoding/json"
	"flag"
	"fmt"
	"slices"
	"strings"
	"sync"
	"testing"
	"time"

	tea "github.com/charmbracelet/bubbletea"

	"github.com/ghmeier/pr-tui/internal/plugin"
	"github.com/ghmeier/pr-tui/internal/plugin/plugintest"
)

// eventListener is a plugin that keeps the events it is told about.
type eventListener struct {
	mutex  sync.Mutex
	events []plugin.Event
}

func (listener *eventListener) plugin() plugin.Plugin {
	return fakeListenerPlugin{listener: listener}
}

func (listener *eventListener) received() []plugin.Event {
	listener.mutex.Lock()
	defer listener.mutex.Unlock()
	return append([]plugin.Event(nil), listener.events...)
}

type fakeListenerPlugin struct{ listener *eventListener }

func (fakeListenerPlugin) Name() string { return "listener" }

func (fakeListenerPlugin) Flags(*flag.FlagSet) {}

func (fake fakeListenerPlugin) Setup(host *plugin.Host) error {
	host.Subscribe(func(events []plugin.Event) tea.Cmd {
		fake.listener.mutex.Lock()
		defer fake.listener.mutex.Unlock()
		fake.listener.events = append(fake.listener.events, events...)
		return nil
	})
	return nil
}

func eventually(t *testing.T, description string, check func() bool) {
	t.Helper()
	deadline := time.Now().Add(5 * time.Second)
	for !check() {
		if time.Now().After(deadline) {
			t.Fatalf("timed out waiting for %s", description)
		}
		time.Sleep(10 * time.Millisecond)
	}
}

func TestAnswerLineNamesTheReplyToolAndTheSessionAndForbidsSendMessage(t *testing.T) {
	line := answerLine("storefront-1")

	for _, expected := range []string{"prs tool reply", `"storefront-1"`, "Do not answer with SendMessage"} {
		if !strings.Contains(line, expected) {
			t.Errorf("answer line %q does not contain %q", line, expected)
		}
	}
}

func TestReplyPublishesASessionReplyEventWithTheFullTextInDetail(t *testing.T) {
	fixture := newBoardFixture()
	listener := &eventListener{}
	client := fixture.serve(t, &fakeProvider{}, listener.plugin())
	message := "Renamed the helper.\nThe tests pass."

	_, failed := client.Call(t, "reply", map[string]any{"session": "storefront-1", "message": message, "pull_request": fixture.signIn.URL})

	if failed {
		t.Fatal("the call failed")
	}
	eventually(t, "the event", func() bool { return len(listener.received()) == 1 })
	event := listener.received()[0]
	if event.Kind != EventSessionReply || event.Summary != "storefront-1: Renamed the helper." {
		t.Fatalf("event = %+v", event)
	}
	if !strings.Contains(event.Detail, message) || !strings.Contains(event.Detail, fixture.signIn.URL) {
		t.Fatalf("detail = %q", event.Detail)
	}
}

func TestReplyWithoutAMessageIsAToolErrorAndPublishesNothing(t *testing.T) {
	fixture := newBoardFixture()
	listener := &eventListener{}
	client := fixture.serve(t, &fakeProvider{}, listener.plugin())

	_, failed := client.Call(t, "reply", map[string]any{"session": "storefront-1", "message": "  "})
	client.Call(t, "list_sessions", nil)

	if !failed || len(listener.received()) != 0 {
		t.Fatalf("failed = %v, events = %+v", failed, listener.received())
	}
}

func TestListSessionsReportsEachSessionAndTheNewestComesFirst(t *testing.T) {
	fixture := newBoardFixture()
	older := fixture.mentioning("storefront-1", fixture.signIn)
	newer := fixture.mentioning("storefront-2", fixture.tidy)
	newer.LastActive = older.LastActive.Add(time.Hour)
	newer.Status = StatusBusy
	newer.Documents = []string{"plan/2026-11-25-sign-in.md"}
	client := fixture.serve(t, &fakeProvider{sessions: []Session{older, newer}})

	text, failed := client.Call(t, "list_sessions", nil)

	var listed []sessionSummary
	if err := json.Unmarshal([]byte(text), &listed); failed || err != nil || len(listed) != 2 {
		t.Fatalf("text = %q, failed = %v, err = %v", text, failed, err)
	}
	if listed[0].ID != newer.ID || listed[0].Status != StatusBusy || listed[1].ID != older.ID {
		t.Fatalf("listed = %+v", listed)
	}
	mention := fmt.Sprintf("%s/%s#%d", fixture.source.Owner, fixture.source.Name, fixture.tidy.Number)
	if len(listed[0].PullRequests) != 1 || listed[0].PullRequests[0] != mention {
		t.Fatalf("pull requests = %v, expected %q", listed[0].PullRequests, mention)
	}
	if !slices.Equal(listed[0].Documents, newer.Documents) || len(listed[1].Documents) != 0 {
		t.Fatalf("documents = %v and %v, expected %v and none", listed[0].Documents, listed[1].Documents, newer.Documents)
	}
}

func TestMessageSessionSendsToTheSessionWithTheIdAndEndsWithTheReplyLine(t *testing.T) {
	fixture := newBoardFixture()
	session := fixture.mentioning("storefront-1", fixture.signIn)
	other := fixture.mentioning("storefront-2", fixture.tidy)
	provider := &fakeProvider{sessions: []Session{session, other}}
	client := fixture.serve(t, provider)

	_, failed := client.Call(t, "message_session", map[string]any{"session_id": session.ID, "message": "Please rebase."})

	if failed || len(provider.sent) != 1 || provider.sent[0].session.ID != session.ID {
		t.Fatalf("failed = %v, sent = %+v", failed, provider.sent)
	}
	if expected := "Please rebase.\n\n" + answerLine(session.Name); provider.sent[0].text != expected {
		t.Fatalf("text = %q, expected %q", provider.sent[0].text, expected)
	}
}

func TestMessageSessionNamesAnIdNoSessionHasAndSendsNothing(t *testing.T) {
	fixture := newBoardFixture()
	provider := &fakeProvider{sessions: []Session{fixture.mentioning("storefront-1", fixture.signIn)}}
	client := fixture.serve(t, provider)

	text, failed := client.Call(t, "message_session", map[string]any{"session_id": "id-missing", "message": "Hello."})

	if !failed || !strings.Contains(text, "id-missing") || len(provider.sent) != 0 {
		t.Fatalf("text = %q, failed = %v, sent = %+v", text, failed, provider.sent)
	}
}

func TestMessageActionEndsWithTheReplyLineWhenTheToolServerIsConfigured(t *testing.T) {
	fixture := newBoardFixture()
	fixture.toolAddress = "127.0.0.1:7341"
	session := fixture.mentioning("storefront-1", fixture.signIn)
	provider := &fakeProvider{sessions: []Session{session}}
	model := fixture.start(t, provider)
	editorWrites(t, prefillFor(fixture)+"\n\nPlease rename the helper.")

	plugintest.Press(t, model, "c")

	if len(provider.sent) != 1 || !strings.HasSuffix(provider.sent[0].text, "Please rename the helper.\n\n"+answerLine(session.Name)) {
		t.Fatalf("sent = %+v", provider.sent)
	}
}

func TestMessageActionAddsNoReplyLineWhenTheToolServerIsNotConfigured(t *testing.T) {
	fixture := newBoardFixture()
	session := fixture.mentioning("storefront-1", fixture.signIn)
	provider := &fakeProvider{sessions: []Session{session}}
	model := fixture.start(t, provider)
	editorWrites(t, prefillFor(fixture)+"\n\nPlease rename the helper.")

	plugintest.Press(t, model, "c")

	if len(provider.sent) != 1 || strings.Contains(provider.sent[0].text, "prs tool reply") {
		t.Fatalf("sent = %+v", provider.sent)
	}
}
