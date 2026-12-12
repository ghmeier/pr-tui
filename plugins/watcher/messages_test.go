package watcher

import (
	"flag"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"

	tea "github.com/charmbracelet/bubbletea"

	"github.com/ghmeier/pr-tui/internal/plugin"
	"github.com/ghmeier/pr-tui/plugins/agentplans"
	"github.com/ghmeier/pr-tui/plugins/agentplans/agentplanstest"
	"github.com/ghmeier/pr-tui/plugins/pullrequests"
)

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
	opened := editorSaves(t, edited)

	live.press("C")

	if prompt := live.nextPrompt(); !strings.Contains(prompt, "The user says:\n"+edited) {
		t.Fatalf("prompt = %q", prompt)
	}
	live.waitFor("Sent to the watcher")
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

const (
	samplePlanFile  = "plan/2026-12-10-sign-in.md"
	samplePlanTitle = "Plan the sign-in form"
)

func (live *liveWatcher) showPlans() {
	live.press("tab", "tab", "tab")
	live.waitFor(samplePlanTitle)
}

func startWatcherOnPlans(t *testing.T) (live *liveWatcher, storefront string) {
	t.Helper()
	storefront, settings := agentplanstest.List(t, agentplanstest.Plan{File: samplePlanFile, Title: samplePlanTitle, Updated: "2026-12-10"})
	live = startWatcherWithPlugins(t, settings, []string{agentplans.BoardName})
	live.showPlans()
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
}

func (*probeScreen) Init() tea.Cmd { return nil }

func (screen *probeScreen) Update(message tea.Msg) (plugin.Screen, tea.Cmd) {
	if key, isKey := message.(tea.KeyMsg); isKey {
		switch key.String() {
		case "o":
			return screen, screen.selection.RunOffer("send to watcher", screen.probe.comment)
		case "esc":
			return nil, nil
		}
	}
	return screen, nil
}

func (screen *probeScreen) View(int, int) string {
	return "probe screen"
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

func TestCommentSentToTheWatcherQueuesTheCommentMessage(t *testing.T) {
	live, probe := startWithCommentProbe(t)

	live.press("o")

	if prompt := live.nextPrompt(); !strings.Contains(prompt, "The user says:\n"+probe.comment.Message()) {
		t.Fatalf("prompt = %q", prompt)
	}
}
