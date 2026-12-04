package agentsessions

import (
	"os"
	"path/filepath"
	"slices"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/ghmeier/pr-tui/internal/plugin/plugintest"
	"github.com/ghmeier/pr-tui/internal/shell"
)

// windowCommands records the commands that the tool ran instead of opening a window.
type windowCommands struct {
	mutex sync.Mutex
	ran   [][]string
}

func (commands *windowCommands) all() [][]string {
	commands.mutex.Lock()
	defer commands.mutex.Unlock()
	return append([][]string(nil), commands.ran...)
}

func recordWindowCommands(t *testing.T) *windowCommands {
	t.Helper()
	commands := &windowCommands{}
	original := shell.Run
	t.Cleanup(func() { shell.Run = original })
	shell.Run = func(arguments ...string) ([]byte, error) {
		commands.mutex.Lock()
		defer commands.mutex.Unlock()
		commands.ran = append(commands.ran, arguments)
		return nil, nil
	}
	return commands
}

// freezeStartClock stops the clock of the ten minute rule. The returned time can be moved.
func freezeStartClock(t *testing.T) *time.Time {
	t.Helper()
	frozen := time.Date(2026, 12, 4, 10, 0, 0, 0, time.UTC)
	original := clock
	clock = func() time.Time { return frozen }
	t.Cleanup(func() { clock = original })
	return &frozen
}

// startFixture is a board where the viewer's own pull request has a checkout on disk and the
// window command is set. The other pull request is the viewer's colleague's, so it is outside agent_tiers.
func startFixture(t *testing.T) (boardFixture, string) {
	t.Helper()
	fixture := newBoardFixture()
	fixture.signIn.Author = "viewer"
	fixture.cloneRoot = t.TempDir()
	fixture.windowCommand = []string{"open-window", "--cwd={directory}"}
	checkout := filepath.Join(fixture.cloneRoot, fixture.source.Name)
	if err := os.Mkdir(checkout, 0o755); err != nil {
		t.Fatal(err)
	}
	return fixture, checkout
}

// servedAfterLoad serves the tools and waits for the board to have both pull requests.
func (fixture boardFixture) servedAfterLoad(t *testing.T, provider *fakeProvider) *plugintest.ToolClient {
	t.Helper()
	client := fixture.serve(t, provider)
	eventually(t, "the board to load", func() bool {
		text, _ := client.Call(t, "list_pull_requests", nil)
		return strings.Contains(text, fixture.signIn.URL) && strings.Contains(text, fixture.tidy.URL)
	})
	return client
}

func startSession(t *testing.T, client *plugintest.ToolClient, url string) (string, bool) {
	t.Helper()
	return client.Call(t, "start_session", map[string]any{"pull_request": url, "prompt": "CI failed on the lint step. Fix it."})
}

func TestStartSessionRunsTheWindowCommandInTheCheckoutWithTheProvidersCommandLine(t *testing.T) {
	fixture, checkout := startFixture(t)
	commands := recordWindowCommands(t)
	client := fixture.servedAfterLoad(t, &fakeProvider{})

	_, failed := startSession(t, client, fixture.signIn.URL)

	name := fixture.source.Name + "-1"
	prompt := "CI failed on the lint step. Fix it.\n\nThis session was started by prs for " + fixture.signIn.URL +
		". To answer prs, call the prs tool reply with session \"" + name + "\"."
	expected := []string{"open-window", "--cwd=" + checkout, "fake-agent", "--name", name, prompt}
	if ran := commands.all(); failed || len(ran) != 1 || !slices.Equal(ran[0], expected) {
		t.Fatalf("failed = %v, ran = %q, expected %q", failed, ran, expected)
	}
}

func TestStartSessionRefusesWithoutAWindowCommandAndRunsNothing(t *testing.T) {
	fixture, _ := startFixture(t)
	fixture.windowCommand = nil
	commands := recordWindowCommands(t)
	client := fixture.servedAfterLoad(t, &fakeProvider{})

	text, failed := startSession(t, client, fixture.signIn.URL)

	if !failed || !strings.Contains(text, "[agent_sessions] window_command") || !strings.HasSuffix(text, "; no session was started") || len(commands.all()) != 0 {
		t.Fatalf("text = %q, failed = %v, ran = %q", text, failed, commands.all())
	}
}

func TestStartSessionRefusesAPullRequestOutsideAgentTiersAndRunsNothing(t *testing.T) {
	fixture, _ := startFixture(t)
	commands := recordWindowCommands(t)
	client := fixture.servedAfterLoad(t, &fakeProvider{})

	text, failed := startSession(t, client, fixture.tidy.URL)

	if !failed || !strings.Contains(text, "[pull_requests] agent_tiers") || len(commands.all()) != 0 {
		t.Fatalf("text = %q, failed = %v, ran = %q", text, failed, commands.all())
	}
}

func TestStartSessionRefusesWhenALiveSessionWorksOnThePullRequestAndNamesIt(t *testing.T) {
	fixture, _ := startFixture(t)
	commands := recordWindowCommands(t)
	live := fixture.mentioning("storefront-1", fixture.signIn)
	client := fixture.servedAfterLoad(t, &fakeProvider{sessions: []Session{live}})

	text, failed := startSession(t, client, fixture.signIn.URL)

	if !failed || !strings.Contains(text, live.ID) || !strings.Contains(text, live.Name) || !strings.Contains(text, "message_session") || len(commands.all()) != 0 {
		t.Fatalf("text = %q, failed = %v, ran = %q", text, failed, commands.all())
	}
}

func TestStartSessionRefusesASecondStartWithinTenMinutes(t *testing.T) {
	fixture, _ := startFixture(t)
	commands := recordWindowCommands(t)
	now := freezeStartClock(t)
	client := fixture.servedAfterLoad(t, &fakeProvider{})
	startSession(t, client, fixture.signIn.URL)

	*now = now.Add(9 * time.Minute)
	text, failed := startSession(t, client, fixture.signIn.URL)

	if !failed || !strings.Contains(text, "10:00") || len(commands.all()) != 1 {
		t.Fatalf("text = %q, failed = %v, ran = %q", text, failed, commands.all())
	}
}

func TestStartSessionStartsAgainAfterTenMinutes(t *testing.T) {
	fixture, _ := startFixture(t)
	commands := recordWindowCommands(t)
	now := freezeStartClock(t)
	client := fixture.servedAfterLoad(t, &fakeProvider{})
	startSession(t, client, fixture.signIn.URL)

	*now = now.Add(10 * time.Minute)
	_, failed := startSession(t, client, fixture.signIn.URL)

	if failed || len(commands.all()) != 2 {
		t.Fatalf("failed = %v, ran = %q", failed, commands.all())
	}
}
