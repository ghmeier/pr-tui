package watcher

import (
	"encoding/json"
	"flag"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"testing"

	tea "github.com/charmbracelet/bubbletea"

	"github.com/ghmeier/pr-tui/internal/plugin"
	"github.com/ghmeier/pr-tui/internal/shell"
	"github.com/ghmeier/pr-tui/plugins/agentplans"
	"github.com/ghmeier/pr-tui/plugins/pullrequests"
)

// editorSaves replaces the editor with one that saves the text, or leaves the file as it was when
// the text is empty, and collects what the editor opened with.
func editorSaves(t *testing.T, text string) *[]string {
	t.Helper()
	opened := &[]string{}
	original := plugin.RunEditor
	t.Cleanup(func() { plugin.RunEditor = original })
	plugin.RunEditor = func(path string, finished func(error) tea.Msg) tea.Cmd {
		return func() tea.Msg {
			contents, _ := os.ReadFile(path)
			*opened = append(*opened, string(contents))
			if text != "" {
				os.WriteFile(path, []byte(text), 0o600)
			}
			return finished(nil)
		}
	}
	return opened
}

func TestMessageWatcherKeyQueuesTheEditedTextForThePullRequest(t *testing.T) {
	live := startWatcher(t, "")
	edited := live.signIn.MessagePrefill() + "Please look at the failing build."
	editorSaves(t, edited)

	live.press("C")

	if prompt := live.nextPrompt(); !strings.Contains(prompt, "The user says:\n"+edited) {
		t.Fatalf("prompt = %q", prompt)
	}
	live.waitFor("Sent to the watcher")
}

func TestMessageWatcherKeyOpensTheEditorOnTheSelectedPullRequest(t *testing.T) {
	live := startWatcher(t, "")
	opened := editorSaves(t, "")

	live.press("C")

	live.waitFor("Nothing sent")
	if len(*opened) != 1 || (*opened)[0] != live.signIn.MessagePrefill() {
		t.Fatalf("the editor opened with %q", *opened)
	}
}

func TestMessageWatcherKeySendsNothingWhenTheEditedTextIsUnchanged(t *testing.T) {
	live := startWatcher(t, "")
	editorSaves(t, live.signIn.MessagePrefill())

	live.press("C")

	live.waitFor("Nothing sent")
	live.assertNoTurn()
}

func TestWatcherMessageSaysItWaitsWhileWakingIsPaused(t *testing.T) {
	live := startWatcher(t, "")
	editorSaves(t, live.signIn.MessagePrefill()+"Hold off on merging.")
	live.showWatcher()
	live.press("right", "p")
	live.waitFor(pausedRowText)
	live.showPullRequests()

	live.press("C")

	live.waitFor("The watcher is paused; it reads this when it resumes")
}

// planProvider names nobody, because no test of the plans board needs an author's account.
type planProvider struct{}

func (planProvider) Logins(string, map[string]string) (map[string]string, error) {
	return map[string]string{}, nil
}

var registerPlanProviderOnce sync.Once

const planProviderName = "no-accounts"

// registerPlanProvider makes the agent plans provider selectable for the rest of the test run.
func registerPlanProvider() {
	registerPlanProviderOnce.Do(func() {
		agentplans.RegisterProvider(planProviderName, func() (agentplans.Provider, error) { return planProvider{}, nil })
	})
}

const (
	samplePlanFile  = "plan/2026-12-10-sign-in.md"
	samplePlanTitle = "Plan the sign-in form"
)

// startWatcherOnPlans runs the watcher beside the pull request board and a plans board that lists
// one plan in a checkout named storefront, and shows the plans board.
func startWatcherOnPlans(t *testing.T) (live *liveWatcher, storefront string) {
	t.Helper()
	registerPlanProvider()
	storefront = filepath.Join(t.TempDir(), "storefront")
	if err := os.MkdirAll(filepath.Join(storefront, ".apl", "plan"), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(storefront, ".apl", samplePlanFile), []byte("# Sign in\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	listing, err := json.Marshal(map[string]any{"files": []map[string]any{{
		"file": samplePlanFile, "type": "plan", "links": []any{},
		"meta": map[string]any{"title": samplePlanTitle, "status": "active", "tags": []string{}, "updated": "2026-12-10"},
	}}})
	if err != nil {
		t.Fatal(err)
	}
	original := shell.RunIn
	t.Cleanup(func() { shell.RunIn = original })
	shell.RunIn = func(_ string, arguments ...string) ([]byte, error) {
		switch {
		case arguments[0] == "git":
			return nil, fmt.Errorf("no history")
		case arguments[1] == "types":
			return []byte(`{"types":[{"name":"plan","statuses":["draft","active"]}]}`), nil
		}
		return listing, nil
	}
	settings := fmt.Sprintf("[agent_plans]\nprovider = %q\nrepositories = [%q]\n", planProviderName, storefront)
	live = startWatcherWithPlugins(t, settings, []string{agentplans.BoardName})
	live.press("tab", "tab", "tab")
	live.waitFor(samplePlanTitle)
	return live, storefront
}

func TestMessageWatcherKeyOnAPlanQueuesTheEditedTextOpeningWithTheDocumentPrefill(t *testing.T) {
	live, storefront := startWatcherOnPlans(t)
	opening := fmt.Sprintf("About plan: %s\nFile: .apl/%s\nRepository: %s\nStatus: active\n\n", samplePlanTitle, samplePlanFile, filepath.Base(storefront))
	edited := opening + "Please cover password resets."
	opened := editorSaves(t, edited)

	live.press("C")

	if prompt := live.nextPrompt(); !strings.Contains(prompt, "The user says:\n"+edited) {
		t.Fatalf("prompt = %q", prompt)
	}
	if len(*opened) != 1 || (*opened)[0] != opening {
		t.Fatalf("the editor opened with %q, expected %q", *opened, opening)
	}
}

// commentProbe stands in for the diff and description screens: a screen opened with "z" from the
// pull request board that shows what the board offers for a comment, and hands it a comment when
// "o" is pressed.
type commentProbe struct {
	comment pullrequests.Comment
}

func (*commentProbe) Name() string { return "probe" }

func (*commentProbe) Flags(*flag.FlagSet) {}

func (probe *commentProbe) Setup(host *plugin.Host) error {
	host.AddAction(pullrequests.BoardName, plugin.Action{Key: "z", Run: func(selection plugin.Selection) plugin.Effect {
		return plugin.Effect{Screen: &probeScreen{probe: probe, selection: selection}}
	}})
	return nil
}

type probeScreen struct {
	probe     *commentProbe
	selection plugin.Selection
	offered   []plugin.ChoiceOption
}

func (*probeScreen) Init() tea.Cmd { return nil }

func (screen *probeScreen) Update(message tea.Msg) (plugin.Screen, tea.Cmd) {
	if key, isKey := message.(tea.KeyMsg); isKey {
		switch key.String() {
		case "g":
			screen.offered = screen.selection.Offers(pullrequests.CommentKind)
		case "o":
			return screen, screen.selection.RunOffer("send to watcher", screen.probe.comment)
		case "esc":
			return nil, nil
		}
	}
	return screen, nil
}

func (screen *probeScreen) View(int, int) string {
	var shown []string
	for _, option := range screen.offered {
		shown = append(shown, "offered "+option.Key+" "+option.Label)
	}
	return "probe screen\n" + strings.Join(shown, "\n")
}

func (*probeScreen) Help() []string { return nil }

func (*probeScreen) Status() string { return "" }

func startWithCommentProbe(t *testing.T) (*liveWatcher, *commentProbe) {
	t.Helper()
	probe := &commentProbe{}
	live := startWatcher(t, "", probe)
	probe.comment = pullrequests.Comment{
		PullRequest: live.signIn,
		Target:      pullrequests.CommentTarget{Path: "src/sign_in.py", Line: 42, Side: pullrequests.CommentSideNew},
		Body:        "Please rename this.",
	}
	live.press("z")
	live.waitFor("probe screen")
	return live, probe
}

func TestCommentChoiceOffersSendToWatcherUnderW(t *testing.T) {
	live, _ := startWithCommentProbe(t)

	live.press("g")

	live.waitFor("offered w send to watcher")
}

func TestCommentSentToTheWatcherQueuesTheCommentMessage(t *testing.T) {
	live, probe := startWithCommentProbe(t)

	live.press("o")

	if prompt := live.nextPrompt(); !strings.Contains(prompt, "The user says:\n"+probe.comment.Message()) {
		t.Fatalf("prompt = %q", prompt)
	}
}
