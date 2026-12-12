package agentsessions

import (
	"fmt"
	"os"
	"strings"
	"sync"
	"testing"
	"time"

	tea "github.com/charmbracelet/bubbletea"
	"github.com/charmbracelet/x/ansi"

	"github.com/ghmeier/pr-tui/internal/config/configtest"
	"github.com/ghmeier/pr-tui/internal/plugin"
	"github.com/ghmeier/pr-tui/internal/plugin/plugintest"
	"github.com/ghmeier/pr-tui/plugins/agentplans"
	"github.com/ghmeier/pr-tui/plugins/pullrequests"
	"github.com/ghmeier/pr-tui/plugins/pullrequests/pullrequeststest"
)

type fakeProvider struct {
	mutex    sync.Mutex
	sessions []Session
	sent     []sentMessage
	sendErr  error
	settings ProviderSettings
}

type sentMessage struct {
	session Session
	text    string
}

func (provider *fakeProvider) Sessions() ([]Session, error) {
	provider.mutex.Lock()
	defer provider.mutex.Unlock()
	return append([]Session(nil), provider.sessions...), nil
}

func (provider *fakeProvider) Send(session Session, message string) error {
	provider.mutex.Lock()
	defer provider.mutex.Unlock()
	provider.sent = append(provider.sent, sentMessage{session: session, text: message})
	return provider.sendErr
}

func (provider *fakeProvider) StartCommand(name, prompt string) []string {
	return []string{"fake-agent", "--name", name, prompt}
}

func registerTestProvider(t *testing.T, name string, factory ProviderFactory) {
	t.Helper()
	RegisterProvider(name, factory)
	t.Cleanup(func() { providers.Unregister(name) })
}

func registerFake(t *testing.T, provider *fakeProvider) {
	t.Helper()
	registerTestProvider(t, "fake", func(settings ProviderSettings) (Provider, error) {
		provider.settings = settings
		return provider, nil
	})
}

type boardFixture struct {
	toolAddress   string
	source        pullrequests.Repository
	now           func() time.Time
	cloneRoot     string
	windowCommand []string
	signIn        pullrequests.PullRequest
	tidy          pullrequests.PullRequest
	planSettings  string
}

func newBoardFixture() boardFixture {
	source := pullrequests.Repository{Owner: "acme", Name: "storefront"}
	updated := time.Date(2026, 11, 10, 12, 0, 0, 0, time.UTC)
	return boardFixture{
		source: source,
		signIn: pullrequests.PullRequest{
			Repository: source, Number: 1, Title: "Add the sign-in form", URL: "https://example.test/pull/1", Author: "alice", HeadBranch: "feature/sign-in", UpdatedAt: updated,
		},
		tidy: pullrequests.PullRequest{
			Repository: source, Number: 2, Title: "Tidy the build scripts", URL: "https://example.test/pull/2", Author: "bob", HeadBranch: "chore/tidy", UpdatedAt: updated.Add(-time.Hour),
		},
	}
}

func (fixture boardFixture) mentioning(name string, pullRequest pullrequests.PullRequest) Session {
	return Session{
		ID: "id-" + name, Name: name, Repository: fixture.source.Name, Branch: "main", Status: StatusIdle,
		LastActive:   time.Date(2026, 11, 25, 9, 0, 0, 0, time.UTC),
		PullRequests: []PullRequestReference{{Repository: fixture.source.Owner + "/" + fixture.source.Name, Number: pullRequest.Number}},
	}
}

func onBranch(name, repository, branch string) Session {
	return Session{ID: "id-" + name, Name: name, Repository: repository, Branch: branch, Status: StatusIdle, LastActive: time.Date(2026, 11, 25, 9, 0, 0, 0, time.UTC)}
}

func (fixture boardFixture) start(t *testing.T, provider *fakeProvider) *plugin.Model {
	t.Helper()
	return fixture.startWith(t, provider)
}

func (fixture boardFixture) startWith(t *testing.T, provider *fakeProvider, others ...plugin.Plugin) *plugin.Model {
	t.Helper()
	model := fixture.host(t, provider, others...).Model()
	plugintest.Start(t, model)
	plugintest.Resize(t, model, 200, 30)
	return model
}

func (fixture boardFixture) serve(t *testing.T, provider *fakeProvider, others ...plugin.Plugin) *plugintest.ToolClient {
	t.Helper()
	fixture.toolAddress = plugintest.FreeAddress(t)
	host := fixture.host(t, provider, others...)
	return plugintest.ServeTools(t, host.ToolServerURL(), host.Model())
}

func (fixture boardFixture) host(t *testing.T, provider *fakeProvider, others ...plugin.Plugin) *plugin.Host {
	t.Helper()
	registerFake(t, provider)
	pullRequestProvider := &pullrequeststest.Provider{Source: fixture.source, Open: []pullrequests.PullRequest{fixture.signIn, fixture.tidy}}
	enabled := []string{fmt.Sprintf("%q", pullrequests.BoardName), fmt.Sprintf("%q", pluginName)}
	if fixture.planSettings != "" {
		enabled = append(enabled, fmt.Sprintf("%q", agentplans.BoardName))
	}
	for _, other := range others {
		enabled = append(enabled, fmt.Sprintf("%q", other.Name()))
	}
	text := fmt.Sprintf("plugins = [%s]\n[pull_requests]\nprovider = %q\n[agent_sessions]\nprovider = \"fake\"\n",
		strings.Join(enabled, ", "), pullrequeststest.Register(t, pullRequestProvider))
	if fixture.cloneRoot != "" {
		text = strings.Replace(text, "[agent_sessions]", fmt.Sprintf("clone_root = %q\n[agent_sessions]", fixture.cloneRoot), 1)
	}
	if len(fixture.windowCommand) > 0 {
		quoted := make([]string, len(fixture.windowCommand))
		for index, argument := range fixture.windowCommand {
			quoted[index] = fmt.Sprintf("%q", argument)
		}
		text = strings.Replace(text, "provider = \"fake\"\n", "provider = \"fake\"\nwindow_command = ["+strings.Join(quoted, ", ")+"]\n", 1)
	}
	if fixture.planSettings != "" {
		text += fixture.planSettings
	}
	if fixture.toolAddress != "" {
		text += fmt.Sprintf("[mcp]\naddress = %q\n", fixture.toolAddress)
	}
	var plugins []plugin.Plugin
	for _, registered := range plugin.Registered() {
		if fixture.now == nil || registered.Name() != pluginName {
			plugins = append(plugins, registered)
		}
	}
	if fixture.now != nil {
		plugins = append(plugins, &agentSessionsPlugin{now: fixture.now})
	}
	host, err := plugin.NewHost("config.toml", configtest.Load(t, text), append(plugins, others...))
	if err != nil {
		t.Fatal(err)
	}
	return host
}

func screenLines(model *plugin.Model) []string {
	return strings.Split(ansi.Strip(model.View()), "\n")
}

func lineWith(model *plugin.Model, text string) string {
	for _, line := range screenLines(model) {
		if strings.Contains(line, text) {
			return line
		}
	}
	return ""
}

func statusLine(model *plugin.Model) string {
	lines := screenLines(model)
	return lines[len(lines)-2]
}

type editorSession struct {
	opened []string
}

func editorWrites(t *testing.T, text string) *editorSession {
	t.Helper()
	session := &editorSession{}
	original := plugin.RunEditor
	t.Cleanup(func() { plugin.RunEditor = original })
	plugin.RunEditor = func(path string, finished func(error) tea.Msg) tea.Cmd {
		return func() tea.Msg {
			opened, _ := os.ReadFile(path)
			session.opened = append(session.opened, string(opened))
			if text != "" {
				os.WriteFile(path, []byte(text), 0o600)
			}
			return finished(nil)
		}
	}
	return session
}
