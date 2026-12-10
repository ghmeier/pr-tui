package watcher

import (
	"errors"
	"fmt"
	"strings"
	"testing"
	"time"

	tea "github.com/charmbracelet/bubbletea"

	"github.com/ghmeier/pr-tui/internal/config/configtest"
	"github.com/ghmeier/pr-tui/internal/plugin"
	"github.com/ghmeier/pr-tui/internal/plugin/plugintest"
	"github.com/ghmeier/pr-tui/plugins/pullrequests"
	"github.com/ghmeier/pr-tui/plugins/pullrequests/pullrequeststest"
)

// liveWatcher is the pull request board and the Watcher board running together over a fake
// provider, with the tools served.
type liveWatcher struct {
	t        *testing.T
	provider *fakeProvider
	observed *plugintest.ObservedModel
	program  *tea.Program
	client   *plugintest.ToolClient
	publish  func(events ...plugin.Event)
	seen     <-chan string
	signIn   pullrequests.PullRequest
	tidy     pullrequests.PullRequest
}

// startWatcher runs both boards, with turns that start a millisecond after the first event. The
// extra plugins run beside them.
func startWatcher(t *testing.T, watcherSettings string, extras ...plugin.Plugin) *liveWatcher {
	t.Helper()
	return startWatcherWithPlugins(t, watcherSettings, nil, extras...)
}

// startWatcherWithPlugins is startWatcher with more plugins switched on by name, for plugins that
// are already registered, and with the tables that those plugins read in watcherSettings.
func startWatcherWithPlugins(t *testing.T, watcherSettings string, registeredNames []string, extras ...plugin.Plugin) *liveWatcher {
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
	names := []string{`"` + pullrequests.BoardName + `"`, `"watcher"`, `"publisher"`}
	for _, name := range registeredNames {
		names = append(names, fmt.Sprintf("%q", name))
	}
	for _, extra := range extras {
		names = append(names, fmt.Sprintf("%q", extra.Name()))
	}
	text := fmt.Sprintf("plugins = [%s]\n[pull_requests]\nprovider = %q\n[watcher]\nprovider = \"fake\"\n%s[mcp]\naddress = %q\n",
		strings.Join(names, ", "), pullrequeststest.Register(t, pullRequestProvider), watcherSettings, plugintest.FreeAddress(t))
	host, err := plugin.NewHost("config.toml", configtest.Load(t, text), append(append(plugin.Registered(), publisher), extras...))
	if err != nil {
		t.Fatal(err)
	}
	model := host.Model()
	observed := plugintest.Observe(model)
	live := &liveWatcher{t: t, provider: provider, observed: observed, publish: publisher.host.Publish, seen: publisher.seen, signIn: signIn, tidy: tidy}
	t.Cleanup(model.ServeTools())
	live.program = plugintest.RunProgram(t, observed)
	live.program.Send(tea.WindowSizeMsg{Width: 400, Height: 30})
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
	live.observed.WaitForScreen(live.t, text)
}

// waitUntilGone waits until the screen no longer shows the text.
func (live *liveWatcher) waitUntilGone(text string) {
	live.t.Helper()
	deadline := time.Now().Add(5 * time.Second)
	for strings.Contains(live.observed.Screen(), text) {
		if time.Now().After(deadline) {
			live.t.Fatalf("the screen still showed %q:\n%s", text, live.observed.Screen())
		}
		time.Sleep(5 * time.Millisecond)
	}
}

// showWatcher moves from the pull request board to the Watcher tab, where the chat has the focus
// but is not typing.
func (live *liveWatcher) showWatcher() {
	live.press("tab")
	live.waitFor(summaryHeader)
	live.waitFor("Message the watcher")
}

// focusSuggestions leaves the chat for the suggestions, whose keys then apply.
func (live *liveWatcher) focusSuggestions() {
	live.press("right")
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

// say starts typing in the chat, types the text, sends it, and stops typing.
func (live *liveWatcher) say(text string) {
	live.press("enter")
	for _, character := range text {
		live.press(string(character))
	}
	live.press("enter")
	live.press("esc")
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

	live.say("Check the sign-in form again.")

	prompt := live.nextPrompt()
	if !strings.Contains(prompt, "The user says:\nCheck the sign-in form again.") {
		t.Fatalf("prompt = %q", prompt)
	}
	if !strings.Contains(prompt, pullrequests.EventApproved) {
		t.Fatalf("prompt leaves out the queued event: %q", prompt)
	}
}

func TestEnterInTheChatStartsTypingWithoutSending(t *testing.T) {
	live := startWatcher(t, "")
	live.showWatcher()

	live.press("enter")

	live.waitFor("enter send")
	live.assertNoTurn()
}

func TestTypedTextIsSentWhenEnterIsPressedAndTheChatKeepsTyping(t *testing.T) {
	live := startWatcher(t, "")
	live.showWatcher()
	live.press("enter", "h", "i")

	live.press("enter")

	if prompt := live.nextPrompt(); !strings.Contains(prompt, "hi") {
		t.Fatalf("prompt = %q", prompt)
	}
	live.waitFor("enter send")
}

func TestEscapeWhileTypingStopsTypingAndKeepsTheDraftUnsent(t *testing.T) {
	live := startWatcher(t, "")
	live.showWatcher()
	live.press("enter", "d", "r", "a", "f", "t")

	live.press("esc")

	live.waitFor("enter message")
	live.waitFor("> draft")
	live.assertNoTurn()
}

func TestLettersPressedWhileNotTypingDoNotReachTheChatInput(t *testing.T) {
	live := startWatcher(t, "")
	live.showWatcher()

	live.press("z", "x", "y")

	live.waitFor("Message the watcher")
	if screen := live.observed.Screen(); strings.Contains(screen, "> zxy") {
		t.Fatalf("the input took the letters:\n%s", screen)
	}
}

func TestBlankMessageInTheChatSendsNothing(t *testing.T) {
	live := startWatcher(t, "")
	live.showWatcher()

	live.say("   ")

	live.assertNoTurn()
}

func TestChatShowsTheMessageTheReplyAndTheActionsButNotTheReads(t *testing.T) {
	live := startWatcher(t, "")
	live.provider.setOutcome("Turned on auto-merge for storefront #1.", nil)
	live.provider.setToolUses(readOnlyToolUse, actingToolUse)
	live.showWatcher()

	live.say("Merge the sign-in form when it is green.")

	live.waitFor("Turned on auto-merge for storefront #1.")
	screen := live.observed.Screen()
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
	live.wakeWith(pullrequests.EventCIFailed)
	live.nextPrompt()
	live.provider.release <- struct{}{}
	live.say("What is left?")
	live.nextPrompt()
	live.provider.setOutcome("Only the review.", nil)
	live.provider.release <- struct{}{}

	live.waitFor("Only the review.")

	if screen := live.observed.Screen(); strings.Contains(screen, "Nothing to do") || strings.Count(screen, "Watcher · ") != 1 {
		t.Fatalf("the chat shows the idle turn:\n%s", screen)
	}
}

func TestChatShowsATurnWokenByEventsThatActed(t *testing.T) {
	live := startWatcher(t, "")
	live.provider.setOutcome("Nothing to do", nil)
	live.provider.setToolUses(actingToolUse)
	live.showWatcher()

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

	live.say("Merge it.")

	live.waitFor(failed.Name)
	live.waitFor("— failed")
}

func TestChatShowsAFailedTurnWithItsError(t *testing.T) {
	live := startWatcher(t, "")
	live.provider.setOutcome("", errors.New("claude is not logged in"))
	live.showWatcher()

	live.say("Hello?")

	live.waitFor("Failed: claude is not logged in")
}

func TestChatShowsAMessageAsWaitingWhileWakingIsPaused(t *testing.T) {
	live := startWatcher(t, "")
	live.showWatcher()
	live.focusSuggestions()
	live.press("p")
	live.waitFor(pausedRowText)
	live.press("h")

	live.say("Look at the failing build.")

	live.waitFor("You · waiting")
	live.waitFor("Paused: messages wait until you resume")
	live.assertNoTurn()
}

func TestWatcherTabShowsTheChatInputBesideTheSuggestions(t *testing.T) {
	live := startWatcher(t, "")
	live.suggest("merge", "Approved and CI passed.")

	live.showWatcher()
	live.waitFor("Suggests: merge")

	screen := live.observed.Screen()
	titles := lineContaining(t, screen, "Suggestions")
	header := lineContaining(t, screen, summaryHeader)
	if !strings.Contains(titles, "Chat") || strings.Index(titles, "Chat") > strings.Index(titles, "Suggestions") {
		t.Errorf("the chat does not sit left of the suggestions: %q", titles)
	}
	if separator := strings.Index(header, "│"); separator < 0 || separator > strings.Index(header, summaryHeader) {
		t.Errorf("the suggestions header is not right of the chat: %q", header)
	}
	if !strings.Contains(screen, "> Message the watcher") {
		t.Errorf("the chat input is not drawn:\n%s", screen)
	}
}

func TestSuggestionLongerThanThePaneWrapsInsteadOfBeingCut(t *testing.T) {
	live := startWatcher(t, "")
	live.suggest("merge", strings.Repeat("The checks passed and the reviewers approved. ", 8)+"Ship it now.")

	live.showWatcher()

	live.waitFor("now.")
}

// lineContaining is the first line of the screen with the text.
func lineContaining(t *testing.T, screen, text string) string {
	t.Helper()
	for _, line := range strings.Split(screen, "\n") {
		if strings.Contains(line, text) {
			return line
		}
	}
	t.Fatalf("no line shows %q:\n%s", text, screen)
	return ""
}

func TestPausingKeepsEventsQueuedAndResumingRunsOneTurnWithAllOfThem(t *testing.T) {
	live := startWatcher(t, "")
	live.showWatcher()
	live.focusSuggestions()
	live.press("p")
	live.waitFor(pausedRowText)
	first := live.wakeWith(pullrequests.EventCIFailed)
	second := live.wakeWith(pullrequests.EventConflict)

	live.assertNoTurn()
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

	if failed || !strings.Contains(text, "\"suggested\":true") {
		t.Fatalf("text = %q, failed = %v", text, failed)
	}
	live.waitFor(suggestionMark)
	live.showWatcher()
	live.waitFor("Suggests: merge — Approved and CI passed.")
	if screen := live.observed.Screen(); !strings.Contains(screen, "storefront #1") {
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
	pullRequest.Number = 9
	pullRequest.Title = "Remove the old checkout"
	pullRequest.URL = "https://example.test/pull/9"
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
	if screen := live.observed.Screen(); strings.Contains(screen, "First reason.") {
		t.Fatalf("screen = %s", screen)
	}
}

func TestDismissingASuggestionRemovesItsRowAndItsMark(t *testing.T) {
	live := startWatcher(t, "")
	live.suggest("ready", "The draft is complete.")
	live.showWatcher()
	live.focusSuggestions()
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
	live.focusSuggestions()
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

	if screen := live.observed.Screen(); strings.Contains(screen, "watcher suggestion") || strings.Contains(screen, live.signIn.URL) {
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
	if strings.Contains(live.observed.Screen(), "Suggests") {
		t.Fatalf("screen = %s", live.observed.Screen())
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
