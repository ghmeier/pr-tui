package watcher

import (
	"errors"
	"fmt"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	tea "github.com/charmbracelet/bubbletea"
	"github.com/charmbracelet/x/ansi"

	"github.com/ghmeier/pr-tui/internal/config/configtest"
	"github.com/ghmeier/pr-tui/internal/plugin"
	"github.com/ghmeier/pr-tui/internal/plugin/plugintest"
	"github.com/ghmeier/pr-tui/plugins/pullrequests"
	"github.com/ghmeier/pr-tui/plugins/pullrequests/pullrequeststest"
)

// observedModel is the host's model with a copy of the last screen it drew, which a test can read
// while the program runs on another goroutine.
type observedModel struct {
	model  *plugin.Model
	screen atomic.Value
}

func (observed *observedModel) Init() tea.Cmd { return observed.model.Init() }

func (observed *observedModel) Update(message tea.Msg) (tea.Model, tea.Cmd) {
	_, command := observed.model.Update(message)
	observed.screen.Store(ansi.Strip(observed.model.View()))
	return observed, command
}

func (observed *observedModel) View() string { return observed.model.View() }

func (observed *observedModel) ServeTools() func() { return observed.model.ServeTools() }

func (observed *observedModel) text() string {
	screen, _ := observed.screen.Load().(string)
	return screen
}

// liveWatcher is the pull request board and the Watcher board running together over a fake
// provider, with the tools served.
type liveWatcher struct {
	t        *testing.T
	provider *fakeProvider
	observed *observedModel
	program  *tea.Program
	client   *plugintest.ToolClient
	publish  func(events ...plugin.Event)
	seen     <-chan string
	signIn   pullrequests.PullRequest
	tidy     pullrequests.PullRequest
}

// startWatcher runs both boards, with turns that start a millisecond after the first event.
func startWatcher(t *testing.T, watcherSettings string) *liveWatcher {
	t.Helper()
	original := settleDelay
	settleDelay = time.Millisecond
	t.Cleanup(func() { settleDelay = original })
	provider := newFakeProvider()
	registerFake(t, provider)
	source := pullrequests.Repository{Owner: "acme", Name: "storefront"}
	updated := time.Date(2026, 11, 10, 12, 0, 0, 0, time.UTC)
	signIn := pullrequests.PullRequest{Repository: source, Number: 1, Title: "Add the sign-in form", URL: "https://example.test/pull/1", Author: "viewer", UpdatedAt: updated}
	tidy := pullrequests.PullRequest{Repository: source, Number: 2, Title: "Tidy the build scripts", URL: "https://example.test/pull/2", Author: "viewer", UpdatedAt: updated.Add(-time.Hour)}
	pullRequestProvider := &pullrequeststest.Provider{Source: source, Open: []pullrequests.PullRequest{signIn, tidy}}
	publisher := &publisherPlugin{}
	text := fmt.Sprintf("plugins = [%q, \"watcher\", \"publisher\"]\n[pull_requests]\nprovider = %q\n[watcher]\nprovider = \"fake\"\n%s[mcp]\naddress = %q\n",
		pullrequests.BoardName, pullrequeststest.Register(t, pullRequestProvider), watcherSettings, plugintest.FreeAddress(t))
	host, err := plugin.NewHost("config.toml", configtest.Load(t, text), append(plugin.Registered(), publisher))
	if err != nil {
		t.Fatal(err)
	}
	observed := &observedModel{model: host.Model()}
	live := &liveWatcher{t: t, provider: provider, observed: observed, publish: publisher.host.Publish, seen: publisher.seen, signIn: signIn, tidy: tidy}
	t.Cleanup(observed.model.ServeTools())
	live.program = plugintest.RunProgram(t, observed)
	live.program.Send(tea.WindowSizeMsg{Width: 200, Height: 30})
	live.client = plugintest.ConnectTools(t, host.ToolServerURL())
	live.waitFor(signIn.Title)
	return live
}

// press sends the keys in order.
func (live *liveWatcher) press(keys ...string) {
	for _, key := range keys {
		live.program.Send(plugintest.KeyMessage(key))
	}
}

// waitFor waits until the screen shows the text.
func (live *liveWatcher) waitFor(text string) {
	live.t.Helper()
	deadline := time.Now().Add(5 * time.Second)
	for !strings.Contains(live.observed.text(), text) {
		if time.Now().After(deadline) {
			live.t.Fatalf("the screen never showed %q:\n%s", text, live.observed.text())
		}
		time.Sleep(5 * time.Millisecond)
	}
}

// waitUntilGone waits until the screen no longer shows the text.
func (live *liveWatcher) waitUntilGone(text string) {
	live.t.Helper()
	deadline := time.Now().Add(5 * time.Second)
	for strings.Contains(live.observed.text(), text) {
		if time.Now().After(deadline) {
			live.t.Fatalf("the screen still showed %q:\n%s", text, live.observed.text())
		}
		time.Sleep(5 * time.Millisecond)
	}
}

// showWatcher moves from the pull request board to the Watcher board.
func (live *liveWatcher) showWatcher() {
	live.press("tab")
	live.waitFor(summaryHeader)
}

// showPullRequests moves back to the pull request board.
func (live *liveWatcher) showPullRequests() {
	live.press("shift+tab")
	live.waitFor(live.signIn.Title)
}

// wakeWith publishes a pull request event, which starts a turn.
func (live *liveWatcher) wakeWith(kind string) plugin.Event {
	event := plugin.Event{Board: pullrequests.BoardName, RowKey: live.signIn.URL, Kind: kind, Summary: "storefront #1: " + kind}
	live.publish(event)
	return event
}

// waitForEvent waits until an event of the kind is published.
func (live *liveWatcher) waitForEvent(kind string) {
	live.t.Helper()
	deadline := time.After(5 * time.Second)
	for {
		select {
		case seen := <-live.seen:
			if seen == kind {
				return
			}
		case <-deadline:
			live.t.Fatalf("no %s event", kind)
		}
	}
}

func (live *liveWatcher) nextPrompt() string {
	live.t.Helper()
	select {
	case prompt := <-live.provider.prompts:
		return prompt
	case <-time.After(5 * time.Second):
		live.t.Fatal("no turn started")
		return ""
	}
}

func (live *liveWatcher) suggest(action, reason string) (string, bool) {
	live.t.Helper()
	return live.client.Call(live.t, "suggest", map[string]any{"pull_request": live.signIn.URL, "action": action, "reason": reason})
}

// summaryHeader is a column header that only the Watcher board draws. The words "Pull request" are
// no sign of it, because the pull request board's tab says "Pull requests".
const summaryHeader = "Summary"

// pausedRowText is part of the row that says waking is paused.
const pausedRowText = "Press p to resume"

// openChat opens the chat screen from the Watcher board.
func (live *liveWatcher) openChat() {
	live.press("c")
	live.waitFor("Message the watcher")
}

// say types the text into the chat and sends it.
func (live *liveWatcher) say(text string) {
	for _, character := range text {
		live.press(string(character))
	}
	live.press("enter")
}

// actingToolUse is a call of a tool that changes something, which the chat shows.
var actingToolUse = ToolUse{Name: "enable_auto_merge", Input: `{"pull_request":"https://example.test/pull/1"}`}

// readOnlyToolUse is a call of a tool that only reads, which the chat leaves out.
var readOnlyToolUse = ToolUse{Name: "list_pull_requests"}

func TestMessageTypedInTheChatStartsATurnAtOnceEvenWhenTheHourlyCapIsReached(t *testing.T) {
	live := startWatcher(t, "max_turns_per_hour = 1\n")
	live.showWatcher()
	live.wakeWith(pullrequests.EventCIFailed)
	live.nextPrompt()
	live.wakeWith(pullrequests.EventApproved)
	live.waitForEvent(eventPaused)
	live.openChat()

	live.say("Check the sign-in form again.")

	prompt := live.nextPrompt()
	if !strings.Contains(prompt, "The user says:\nCheck the sign-in form again.") {
		t.Fatalf("prompt = %q", prompt)
	}
	if !strings.Contains(prompt, pullrequests.EventApproved) {
		t.Fatalf("prompt leaves out the queued event: %q", prompt)
	}
}

func TestBlankMessageInTheChatSendsNothing(t *testing.T) {
	live := startWatcher(t, "")
	live.showWatcher()
	live.openChat()

	live.say("   ")

	select {
	case prompt := <-live.provider.prompts:
		t.Fatalf("a turn started: %q", prompt)
	case <-time.After(100 * time.Millisecond):
	}
}

func TestChatShowsTheMessageTheReplyAndTheActionsButNotTheReads(t *testing.T) {
	live := startWatcher(t, "")
	live.provider.setOutcome("Turned on auto-merge for storefront #1.", nil)
	live.provider.setToolUses(readOnlyToolUse, actingToolUse)
	live.showWatcher()
	live.openChat()

	live.say("Merge the sign-in form when it is green.")

	live.waitFor("Turned on auto-merge for storefront #1.")
	screen := live.observed.text()
	for _, shown := range []string{"You · ", "Watcher · ", "Merge the sign-in form when it is green.", actingToolUse.Name, actingToolUse.Input} {
		if !strings.Contains(screen, shown) {
			t.Fatalf("the chat lacks %q:\n%s", shown, screen)
		}
	}
	if strings.Contains(screen, readOnlyToolUse.Name) {
		t.Fatalf("the chat shows a read-only tool:\n%s", screen)
	}
}

func TestChatLeavesOutATurnThatOnlyFoundNothingToDoAfterEvents(t *testing.T) {
	live := startWatcher(t, "")
	live.provider.release = make(chan struct{})
	live.provider.setOutcome("Nothing to do.", nil)
	live.showWatcher()
	live.openChat()
	live.wakeWith(pullrequests.EventCIFailed)
	live.nextPrompt()
	live.provider.release <- struct{}{}
	live.say("What is left?")
	live.nextPrompt()
	live.provider.setOutcome("Only the review.", nil)
	live.provider.release <- struct{}{}

	live.waitFor("Only the review.")

	if screen := live.observed.text(); strings.Contains(screen, "Nothing to do") || strings.Count(screen, "Watcher · ") != 1 {
		t.Fatalf("the chat shows the idle turn:\n%s", screen)
	}
}

func TestChatShowsATurnWokenByEventsThatActed(t *testing.T) {
	live := startWatcher(t, "")
	live.provider.setOutcome("Nothing to do", nil)
	live.provider.setToolUses(actingToolUse)
	live.showWatcher()
	live.openChat()

	live.wakeWith(pullrequests.EventApproved)

	live.waitFor(actingToolUse.Name)
	live.waitFor("Watcher · ")
}

func TestChatMarksAToolUseThatFailed(t *testing.T) {
	live := startWatcher(t, "")
	failed := actingToolUse
	failed.Failed = true
	live.provider.setToolUses(failed)
	live.showWatcher()
	live.openChat()

	live.say("Merge it.")

	live.waitFor(failed.Name)
	live.waitFor("— failed")
}

func TestChatShowsAFailedTurnWithItsError(t *testing.T) {
	live := startWatcher(t, "")
	live.provider.setOutcome("", errors.New("claude is not logged in"))
	live.showWatcher()
	live.openChat()

	live.say("Hello?")

	live.waitFor("Failed: claude is not logged in")
}

func TestChatShowsAMessageAsWaitingWhileWakingIsPaused(t *testing.T) {
	live := startWatcher(t, "")
	live.showWatcher()
	live.press("p")
	live.waitFor(pausedRowText)
	live.openChat()

	live.say("Look at the failing build.")

	live.waitFor("You · waiting")
	live.waitFor("Paused: messages wait until you resume")
	select {
	case prompt := <-live.provider.prompts:
		t.Fatalf("a turn started while paused: %q", prompt)
	case <-time.After(100 * time.Millisecond):
	}
}

func TestWatcherBoardListsSuggestionsAndNoTurns(t *testing.T) {
	live := startWatcher(t, "")
	live.provider.setOutcome("Handled the failure.", nil)
	live.suggest("merge", "Approved and CI passed.")
	live.showWatcher()
	live.waitFor("Suggests: merge")

	live.wakeWith(pullrequests.EventCIFailed)
	live.nextPrompt()
	time.Sleep(200 * time.Millisecond)

	if screen := live.observed.text(); strings.Contains(screen, "Handled the failure.") {
		t.Fatalf("the board shows a turn:\n%s", screen)
	}
}

func TestPausingKeepsEventsQueuedAndResumingRunsOneTurnWithAllOfThem(t *testing.T) {
	live := startWatcher(t, "")
	live.showWatcher()
	live.press("p")
	live.waitFor(pausedRowText)
	first := live.wakeWith(pullrequests.EventCIFailed)
	second := live.wakeWith(pullrequests.EventConflict)

	select {
	case prompt := <-live.provider.prompts:
		t.Fatalf("a turn started while paused: %q", prompt)
	case <-time.After(200 * time.Millisecond):
	}
	live.press("p")

	prompt := live.nextPrompt()
	if !strings.Contains(prompt, first.Summary) || !strings.Contains(prompt, second.Summary) {
		t.Fatalf("prompt = %q", prompt)
	}
	live.waitUntilGone(pausedRowText)
}

func TestSuggestAddsARowAndAMarkOnThePullRequestAndAnEventClearsBoth(t *testing.T) {
	live := startWatcher(t, "")

	text, failed := live.suggest("merge", "Approved and CI passed.")

	if failed || text != "\"ok\"" {
		t.Fatalf("text = %q, failed = %v", text, failed)
	}
	live.waitFor(suggestionMark)
	live.showWatcher()
	live.waitFor("Suggests: merge — Approved and CI passed.")
	if screen := live.observed.text(); !strings.Contains(screen, "storefront #1") {
		t.Fatalf("screen = %s", screen)
	}

	live.publish(plugin.Event{Board: pullrequests.BoardName, RowKey: live.signIn.URL, Kind: pullrequests.EventApproved, Summary: "storefront #1: approved"})

	live.waitUntilGone("Suggests: merge")
	live.showPullRequests()
	live.waitUntilGone(suggestionMark)
}

// departedPullRequest is a pull request that is no longer on the board, by the viewer unless the
// change says otherwise.
func (live *liveWatcher) departedPullRequest(change func(*pullrequests.PullRequest)) pullrequests.Row {
	pullRequest := live.signIn
	pullRequest.Number, pullRequest.Title, pullRequest.URL = 9, "Remove the old checkout", "https://example.test/pull/9"
	if change != nil {
		change(&pullRequest)
	}
	return pullrequests.Row{PullRequest: pullRequest, Viewer: "viewer"}
}

func (live *liveWatcher) publishAbout(row pullrequests.Row, kind string) {
	live.publish(plugin.Event{Board: pullrequests.BoardName, RowKey: row.Key(), Kind: kind, Summary: row.PullRequest.Title + ": " + kind, Row: row})
}

func (live *liveWatcher) assertNoTurn() {
	live.t.Helper()
	select {
	case prompt := <-live.provider.prompts:
		live.t.Fatalf("a turn started: %q", prompt)
	case <-time.After(200 * time.Millisecond):
	}
}

func TestMergedPullRequestOfTheTiersWakesTheWatcherAfterItLeftTheBoard(t *testing.T) {
	live := startWatcher(t, "")
	merged := live.departedPullRequest(nil)

	live.publishAbout(merged, pullrequests.EventMerged)

	prompt := live.nextPrompt()
	if !strings.Contains(prompt, pullrequests.EventMerged+" "+merged.PullRequest.Title) {
		t.Fatalf("prompt = %q", prompt)
	}
}

func TestMergedPullRequestOutsideTheTiersDoesNotWakeTheWatcher(t *testing.T) {
	live := startWatcher(t, "")
	merged := live.departedPullRequest(func(pullRequest *pullrequests.PullRequest) { pullRequest.Author = "someone-else" })

	live.publishAbout(merged, pullrequests.EventMerged)

	live.assertNoTurn()
}

func TestPullRequestThatLeftWithoutAKnownOutcomeDoesNotWakeTheWatcher(t *testing.T) {
	live := startWatcher(t, "")

	live.publishAbout(live.departedPullRequest(nil), pullrequests.EventLeft)

	live.assertNoTurn()
}

func TestEventForAPullRequestThatLeftClearsItsSuggestion(t *testing.T) {
	live := startWatcher(t, "")
	live.suggest("merge", "Approved and CI passed.")
	live.waitFor(suggestionMark)

	live.publish(plugin.Event{Board: pullrequests.BoardName, RowKey: live.signIn.URL, Kind: pullrequests.EventLeft, Summary: "storefront #1: merged or closed"})

	live.showWatcher()
	live.waitUntilGone("Suggests: merge")
}

func TestEventForAnotherPullRequestLeavesTheSuggestionAlone(t *testing.T) {
	live := startWatcher(t, "")
	live.suggest("ready", "The draft is complete.")
	live.waitFor(suggestionMark)

	live.publish(plugin.Event{Board: pullrequests.BoardName, RowKey: live.tidy.URL, Kind: pullrequests.EventApproved, Summary: "storefront #2: approved"})
	live.nextPrompt()
	live.showWatcher()

	live.waitFor("Suggests: mark ready — The draft is complete.")
}

func TestSuggestionForTheSamePullRequestAndActionReplacesTheEarlierReason(t *testing.T) {
	live := startWatcher(t, "")
	live.suggest("merge", "First reason.")
	live.suggest("merge", "Second reason.")
	live.showWatcher()

	live.waitFor("Suggests: merge — Second reason.")
	if screen := live.observed.text(); strings.Contains(screen, "First reason.") {
		t.Fatalf("screen = %s", screen)
	}
}

func TestDismissingASuggestionRemovesItsRowAndItsMark(t *testing.T) {
	live := startWatcher(t, "")
	live.suggest("ready", "The draft is complete.")
	live.showWatcher()
	live.waitFor("Suggests: mark ready")

	live.press("x")

	live.waitUntilGone("Suggests: mark ready")
	live.showPullRequests()
	live.waitUntilGone(suggestionMark)
}

func TestEnterOnASuggestionShowsItsReason(t *testing.T) {
	live := startWatcher(t, "")
	live.suggest("merge", "Approved, and every comment is answered.")
	live.showWatcher()
	live.waitFor("Suggests: merge")

	live.press("enter")

	live.waitFor("every comment is answered")
	live.waitFor(live.signIn.URL)
}

func TestWOnAPullRequestWithASuggestionShowsItsReason(t *testing.T) {
	live := startWatcher(t, "")
	live.suggest("merge", "Approved, and every comment is answered.")
	live.waitFor(suggestionMark)
	live.waitFor("watcher suggestion")

	live.press("w")

	live.waitFor("every comment is answered")
	live.waitFor(live.signIn.URL)
}

func TestWIsNotOfferedOnAPullRequestWithoutASuggestion(t *testing.T) {
	live := startWatcher(t, "")

	live.press("w")
	live.showWatcher()

	if screen := live.observed.text(); strings.Contains(screen, "watcher suggestion") || strings.Contains(screen, live.signIn.URL) {
		t.Fatalf("screen = %s", screen)
	}
}

func TestWShowsBothTheReadyAndTheMergeSuggestionOfAPullRequest(t *testing.T) {
	live := startWatcher(t, "")
	live.suggest("ready", "The draft is complete.")
	live.suggest("merge", "Approved and CI passed.")
	live.waitFor(suggestionMark)

	live.press("w")

	live.waitFor("The draft is complete.")
	live.waitFor("Approved and CI passed.")
}

func TestSuggestForAPullRequestNotOnTheBoardIsAToolError(t *testing.T) {
	live := startWatcher(t, "")

	text, failed := live.client.Call(t, "suggest", map[string]any{"pull_request": "https://example.test/pull/99", "action": "merge", "reason": "Looks done."})

	if !failed || !strings.Contains(text, "https://example.test/pull/99") {
		t.Fatalf("text = %q, failed = %v", text, failed)
	}
	live.showWatcher()
	if strings.Contains(live.observed.text(), "Suggests") {
		t.Fatalf("screen = %s", live.observed.text())
	}
}

func TestSuggestWithAnotherActionIsAToolError(t *testing.T) {
	live := startWatcher(t, "")

	text, failed := live.suggest("enable_auto_merge", "Looks done.")

	if !failed || !strings.Contains(text, "enable_auto_merge") {
		t.Fatalf("text = %q, failed = %v", text, failed)
	}
}

func TestEventAboutAPullRequestOutsideTheWatchersTiersDoesNotWakeIt(t *testing.T) {
	live := startWatcher(t, "tiers = [\"my_drafts\"]\n")

	live.wakeWith(pullrequests.EventCIFailed)

	select {
	case prompt := <-live.provider.prompts:
		t.Fatalf("a turn started for a pull request outside the tiers: %q", prompt)
	case <-time.After(200 * time.Millisecond):
	}
}

func TestEventAboutAPullRequestInsideTheWatchersTiersWakesIt(t *testing.T) {
	live := startWatcher(t, "tiers = [\"my_awaiting_review\"]\n")

	event := live.wakeWith(pullrequests.EventCIFailed)

	if prompt := live.nextPrompt(); !strings.Contains(prompt, event.Summary) {
		t.Fatalf("prompt = %q", prompt)
	}
}

func TestEventAboutAPullRequestThatLeftTheBoardIsDroppedButASessionReplyStillWakes(t *testing.T) {
	live := startWatcher(t, "")
	gone := plugin.Event{Board: pullrequests.BoardName, RowKey: "https://example.test/pull/99", Kind: pullrequests.EventApproved, Summary: "storefront #99: approved"}
	reply := replyEvent("storefront-1: Fixed the test.")

	live.publish(gone)
	live.publish(reply)

	prompt := live.nextPrompt()
	if !strings.Contains(prompt, reply.Summary) || strings.Contains(prompt, gone.Summary) {
		t.Fatalf("prompt = %q", prompt)
	}
}

func TestSuggestForAPullRequestOutsideTheWatchersTiersIsAToolError(t *testing.T) {
	live := startWatcher(t, "tiers = [\"my_drafts\"]\n")

	text, failed := live.suggest("merge", "Approved and CI passed.")

	if !failed || !strings.Contains(text, "[watcher] tiers") || !strings.Contains(text, "storefront #1") {
		t.Fatalf("text = %q, failed = %v", text, failed)
	}
}
