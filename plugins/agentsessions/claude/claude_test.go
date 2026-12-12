package claude

import (
	"context"
	"errors"
	"os"
	"reflect"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/ghmeier/pr-tui/internal/shell"
	"github.com/ghmeier/pr-tui/plugins/agentsessions"
)

func sessionsOf(t *testing.T) []agentsessions.Session {
	t.Helper()
	sessions, err := provider{relayModel: "haiku", cache: newDiscoveryCache()}.Sessions()
	if err != nil {
		t.Fatal(err)
	}
	return sessions
}

func TestStartCommandPassesThePromptAfterTheEndOfFlagsSoALeadingDashStaysText(t *testing.T) {
	command := provider{}.StartCommand("storefront-1", "- Fix the lint step.")

	if expected := []string{"claude", "--name", "storefront-1", "--", "- Fix the lint step."}; !slices.Equal(command, expected) {
		t.Fatalf("command = %q, expected %q", command, expected)
	}
}

func TestSessionsMapsTheStatusOfEachListedSessionIncludingABackgroundState(t *testing.T) {
	fake := installFakeClaude(t)
	background := map[string]any{"sessionId": "id-blocked", "name": "background", "cwd": "/work", "kind": "background", "startedAt": startedAt.UnixMilli(), "state": "blocked"}
	fake.agents = []map[string]any{listed("id-idle", "idle one", "/work", "idle"), listed("id-busy", "busy one", "/work", "busy"), background, listed("id-odd", "odd one", "/work", "starting")}

	sessions := sessionsOf(t)

	expected := []agentsessions.Status{agentsessions.StatusIdle, agentsessions.StatusBusy, agentsessions.StatusBlocked, agentsessions.StatusUnknown}
	for index, status := range expected {
		if sessions[index].Status != status || sessions[index].ID != fake.agents[index]["sessionId"] || sessions[index].Name != fake.agents[index]["name"] {
			t.Fatalf("session %d = %+v, expected status %q", index, sessions[index], status)
		}
	}
}

func TestSessionsTakeDirectoryBranchAndActivityFromTheNewestTranscriptEntries(t *testing.T) {
	fake := installFakeClaude(t)
	fake.agents = []map[string]any{listed("id-1", "storefront-1", "/launch", "idle")}
	older, newer := startedAt.Add(time.Minute), startedAt.Add(time.Hour)
	fake.writeTranscript(t, "id-1", entry("/launch", "main", older, "first"), entry("/worktree", "feature/sign-in", newer, "second"))
	fake.commonDirectories["/worktree"] = "/checkouts/storefront/.git"

	sessions := sessionsOf(t)

	session := sessions[0]
	if session.Branch != "feature/sign-in" || !session.LastActive.Equal(newer) || session.Repository != "storefront" {
		t.Fatalf("session = %+v", session)
	}
	if len(fake.gitDirectories) != 1 || fake.gitDirectories[0] != "/worktree" {
		t.Fatalf("git ran in %v, expected the newest directory", fake.gitDirectories)
	}
}

func TestSessionsKeepASessionWithoutATranscriptWithNoReferences(t *testing.T) {
	fake := installFakeClaude(t)
	fake.agents = []map[string]any{listed("id-1", "storefront-1", "/launch", "idle")}
	fake.commonDirectories["/launch"] = "/checkouts/storefront/.git"

	sessions := sessionsOf(t)

	session := sessions[0]
	if len(sessions) != 1 || len(session.PullRequests) != 0 || len(session.Documents) != 0 || session.Branch != "" {
		t.Fatalf("session = %+v", session)
	}
	if !session.LastActive.Equal(startedAt) || session.Repository != "storefront" {
		t.Fatalf("session = %+v, expected the start time and the repository of the launch directory", session)
	}
}

func TestSessionsCollectPullRequestsAndDocumentsNewestFirstWithoutDuplicates(t *testing.T) {
	fake := installFakeClaude(t)
	fake.agents = []map[string]any{listed("id-1", "storefront-1", "/launch", "idle")}
	fake.writeTranscript(t, "id-1",
		entry("/launch", "main", startedAt, "see https://github.com/acme/storefront/pull/12 and .apl/plan/2026-11-01-sign-in.md"),
		entry("/launch", "main", startedAt, "also https://github.com/acme/billing/pull/7 and .apl/research/passwords.md"),
		entry("/launch", "main", startedAt, "again https://github.com/acme/storefront/pull/12/files and .apl/plan/2026-11-01-sign-in.md"),
	)

	sessions := sessionsOf(t)

	expectedPullRequests := []agentsessions.PullRequestReference{{Repository: "acme/storefront", Number: 12}, {Repository: "acme/billing", Number: 7}}
	if len(sessions[0].PullRequests) != 2 || sessions[0].PullRequests[0] != expectedPullRequests[0] || sessions[0].PullRequests[1] != expectedPullRequests[1] {
		t.Fatalf("pull requests = %v, expected %v", sessions[0].PullRequests, expectedPullRequests)
	}
	expectedDocuments := []string{"plan/2026-11-01-sign-in.md", "research/passwords.md"}
	if len(sessions[0].Documents) != 2 || sessions[0].Documents[0] != expectedDocuments[0] || sessions[0].Documents[1] != expectedDocuments[1] {
		t.Fatalf("documents = %v, expected %v", sessions[0].Documents, expectedDocuments)
	}
}

func TestSessionsCountOnlyWhatTheConversationSaysAsMentions(t *testing.T) {
	fake := installFakeClaude(t)
	fake.agents = []map[string]any{listed("id-1", "storefront-1", "/launch", "idle")}
	toolResult := conversationFields("user", map[string]any{"type": "tool_result", "content": "https://github.com/acme/listed/pull/1 in .apl/plan/listed.md"})
	toolUse := conversationFields("assistant", map[string]any{"type": "tool_use", "input": map[string]any{"url": "https://github.com/acme/fetched/pull/2"}})
	said := conversationFields("user", map[string]any{"type": "text", "text": "please look at https://github.com/acme/storefront/pull/3"})
	fake.writeTranscript(t, "id-1",
		rawEntry("/launch", "main", startedAt, toolResult),
		rawEntry("/launch", "main", startedAt, toolUse),
		rawEntry("/launch", "main", startedAt, said),
	)

	sessions := sessionsOf(t)

	expected := []agentsessions.PullRequestReference{{Repository: "acme/storefront", Number: 3}}
	if !slices.Equal(sessions[0].PullRequests, expected) || len(sessions[0].Documents) != 0 {
		t.Fatalf("pull requests = %v, documents = %v, expected only %v", sessions[0].PullRequests, sessions[0].Documents, expected)
	}
}

func TestSessionsCountAPullRequestLinkEntryAsAMention(t *testing.T) {
	fake := installFakeClaude(t)
	fake.agents = []map[string]any{listed("id-1", "storefront-1", "/launch", "idle")}
	fake.writeTranscript(t, "id-1", rawEntry("/launch", "main", startedAt, map[string]any{
		"type": "pr-link", "prNumber": 21, "prUrl": "https://github.com/acme/storefront/pull/21", "prRepository": "acme/storefront",
	}))

	sessions := sessionsOf(t)

	expected := []agentsessions.PullRequestReference{{Repository: "acme/storefront", Number: 21}}
	if !slices.Equal(sessions[0].PullRequests, expected) {
		t.Fatalf("pull requests = %v, expected %v", sessions[0].PullRequests, expected)
	}
}

func TestSessionsIgnoreABarePullRequestNumber(t *testing.T) {
	fake := installFakeClaude(t)
	fake.agents = []map[string]any{listed("id-1", "storefront-1", "/launch", "idle")}
	fake.writeTranscript(t, "id-1", entry("/launch", "main", startedAt, "fixed #123 and acme/storefront#45"))

	sessions := sessionsOf(t)

	if len(sessions[0].PullRequests) != 0 {
		t.Fatalf("pull requests = %v", sessions[0].PullRequests)
	}
}

func TestSessionsReadOnlyTheLastTwoMebibytesOfATranscript(t *testing.T) {
	fake := installFakeClaude(t)
	fake.agents = []map[string]any{listed("id-1", "storefront-1", "/launch", "idle")}
	padding := entry("/launch", "main", startedAt, strings.Repeat("x", 1000))
	lines := []string{entry("/launch", "main", startedAt, "early https://github.com/acme/storefront/pull/1")}
	for size := 0; size < transcriptTail; size += len(padding) + 1 {
		lines = append(lines, padding)
	}
	lines = append(lines, entry("/launch", "main", startedAt, "late https://github.com/acme/storefront/pull/2"))
	fake.writeTranscript(t, "id-1", lines...)

	sessions := sessionsOf(t)

	if len(sessions[0].PullRequests) != 1 || sessions[0].PullRequests[0].Number != 2 {
		t.Fatalf("pull requests = %v, expected only the late mention", sessions[0].PullRequests)
	}
}

func TestSessionsReadATranscriptAgainWhenItsLastTwoMebibytesHoldNoWholeLine(t *testing.T) {
	fake := installFakeClaude(t)
	fake.agents = []map[string]any{listed("id-1", "storefront-1", "/launch", "idle")}
	fake.writeTranscript(t, "id-1", entry("/launch", "main", startedAt, strings.Repeat("x", transcriptTail+1000)))
	reads := countTranscriptReads(t)
	provider := provider{cache: newDiscoveryCache()}

	provider.Sessions()
	provider.Sessions()

	if *reads != 2 {
		t.Fatalf("reads = %d, expected the unreadable result not to be cached", *reads)
	}
}

func TestSessionsNameTheRepositoryAfterTheParentOfTheGitCommonDirectory(t *testing.T) {
	fake := installFakeClaude(t)
	fake.agents = []map[string]any{listed("id-1", "storefront-1", "/checkouts/storefront.feature", "idle")}
	fake.commonDirectories["/checkouts/storefront.feature"] = "/checkouts/storefront/.git"

	sessions := sessionsOf(t)

	if sessions[0].Repository != "storefront" {
		t.Fatalf("repository = %q", sessions[0].Repository)
	}
}

func TestSessionsLeaveTheRepositoryEmptyWhenGitFails(t *testing.T) {
	fake := installFakeClaude(t)
	fake.agents = []map[string]any{listed("id-1", "scratch-1", "/not/a/repository", "idle")}

	sessions := sessionsOf(t)

	if len(sessions) != 1 || sessions[0].Repository != "" {
		t.Fatalf("sessions = %+v", sessions)
	}
}

var recipient = agentsessions.Session{ID: "id-1", Name: "storefront-1"}

func TestSendRunsTheRelayWithTheExactArgumentsAndPromptOnStandardInput(t *testing.T) {
	fake := installFakeClaude(t)
	fake.agents = []map[string]any{listed("id-1", recipient.Name, "/launch", "idle")}

	err := provider{relayModel: "haiku"}.Send(recipient, "Please rename the helper.\nThanks.")

	expectedArguments := []string{
		"claude", "-p", "--safe-mode", "--model", "haiku", "--effort", "low", "--no-session-persistence", "--name", relayName,
		"--strict-mcp-config", "--tools=SendMessage", "--allowed-tools=SendMessage", "--output-format", "json", "--system-prompt", relayInstructions,
	}
	if err != nil || len(fake.relayRuns) != 1 || strings.Join(fake.relayRuns[0], "\x00") != strings.Join(expectedArguments, "\x00") {
		t.Fatalf("error = %v, relay runs = %q", err, fake.relayRuns)
	}
	if expected := "Recipient: storefront-1\nMessage:\nPlease rename the helper.\nThanks."; fake.relayInputs[0] != expected {
		t.Fatalf("standard input = %q, expected %q", fake.relayInputs[0], expected)
	}
}

func TestSendUsesTheConfiguredRelayModel(t *testing.T) {
	fake := installFakeClaude(t)
	fake.agents = []map[string]any{listed("id-1", recipient.Name, "/launch", "idle")}

	err := provider{relayModel: "sonnet"}.Send(recipient, "hello")

	if err != nil || fake.relayRuns[0][4] != "sonnet" {
		t.Fatalf("error = %v, arguments = %q", err, fake.relayRuns[0])
	}
}

func TestSendFailsWithTheResultTextWhenTheRelayDoesNotReportSent(t *testing.T) {
	fake := installFakeClaude(t)
	fake.agents = []map[string]any{listed("id-1", recipient.Name, "/launch", "idle")}
	fake.relayOutput = `{"is_error":false,"result":"not sent: no agent named storefront-1"}`

	err := provider{relayModel: "haiku"}.Send(recipient, "hello")

	if err == nil || err.Error() != "not sent: no agent named storefront-1" {
		t.Fatalf("error = %v", err)
	}
}

func TestSendAcceptsASentResultIgnoringCaseAndTrailingPunctuation(t *testing.T) {
	fake := installFakeClaude(t)
	fake.agents = []map[string]any{listed("id-1", recipient.Name, "/launch", "idle")}
	fake.relayOutput = `{"is_error":false,"result":" Sent.\n"}`

	err := provider{relayModel: "haiku"}.Send(recipient, "hello")

	if err != nil {
		t.Fatalf("error = %v", err)
	}
}

func TestSendFailsWhenTheRelayReportsAnError(t *testing.T) {
	fake := installFakeClaude(t)
	fake.agents = []map[string]any{listed("id-1", recipient.Name, "/launch", "idle")}
	fake.relayOutput = `{"is_error":true,"result":"sent"}`

	err := provider{relayModel: "haiku"}.Send(recipient, "hello")

	if err == nil {
		t.Fatal("expected an error")
	}
}

func TestSendFailsWithAPlainMessageWhenTheRelayPrintsSomethingThatIsNotJSON(t *testing.T) {
	fake := installFakeClaude(t)
	fake.agents = []map[string]any{listed("id-1", recipient.Name, "/launch", "idle")}
	fake.relayOutput = "Warning: something\nsent"

	err := provider{relayModel: "haiku"}.Send(recipient, "hello")

	if err == nil || !strings.Contains(err.Error(), "Warning: something") || strings.Contains(err.Error(), "\n") {
		t.Fatalf("error = %v", err)
	}
}

func TestSendFailsWhenTheRelayCannotRun(t *testing.T) {
	fake := installFakeClaude(t)
	fake.agents = []map[string]any{listed("id-1", recipient.Name, "/launch", "idle")}
	fake.relayError = errors.New("not logged in")

	err := provider{relayModel: "haiku"}.Send(recipient, "hello")

	if !errors.Is(err, fake.relayError) {
		t.Fatalf("error = %v", err)
	}
}

func TestSendLimitsTheRelayAndSaysSoWhenItDoesNotFinishInTime(t *testing.T) {
	fake := installFakeClaude(t)
	fake.agents = []map[string]any{listed("id-1", recipient.Name, "/launch", "idle")}
	fake.relayError = context.DeadlineExceeded

	err := provider{relayModel: "haiku"}.Send(recipient, "hello")

	if !fake.relayLimited {
		t.Fatal("the relay ran without a time limit")
	}
	if err == nil || err.Error() != "the relay did not finish within 5 minutes" {
		t.Fatalf("error = %v", err)
	}
}

func TestSendRefusesWithoutRunningTheRelayWhenTwoSessionsShareTheName(t *testing.T) {
	fake := installFakeClaude(t)
	fake.agents = []map[string]any{listed("id-1", recipient.Name, "/launch", "idle"), listed("id-2", recipient.Name, "/other", "busy")}

	err := provider{relayModel: "haiku"}.Send(recipient, "hello")

	if err == nil || err.Error() != "Two Claude sessions are named storefront-1; rename one with /rename" {
		t.Fatalf("error = %v", err)
	}
	if len(fake.relayRuns) != 0 {
		t.Fatalf("the relay ran: %q", fake.relayRuns)
	}
}

// countTranscriptReads counts how often a transcript file is opened.
func countTranscriptReads(t *testing.T) *int {
	t.Helper()
	original := openTranscript
	t.Cleanup(func() { openTranscript = original })
	reads := 0
	openTranscript = func(path string) (*os.File, error) {
		reads++
		return os.Open(path)
	}
	return &reads
}

func TestSessionsDoNotReadATranscriptAgainWhileItIsUnchanged(t *testing.T) {
	fake := installFakeClaude(t)
	fake.agents = []map[string]any{listed("id-1", "storefront-1", "/launch", "idle")}
	fake.writeTranscript(t, "id-1", entry("/launch", "main", startedAt, "see https://github.com/acme/storefront/pull/1"))
	reads := countTranscriptReads(t)
	provider := provider{cache: newDiscoveryCache()}
	first, err := provider.Sessions()
	if err != nil {
		t.Fatal(err)
	}

	second, err := provider.Sessions()

	if err != nil || *reads != 1 {
		t.Fatalf("reads = %d, error = %v, expected 1", *reads, err)
	}
	if !reflect.DeepEqual(second, first) {
		t.Fatalf("second listing = %+v, first = %+v", second, first)
	}
}

func TestSessionsReadATranscriptAgainWhenItsSizeOrModificationTimeChanges(t *testing.T) {
	fake := installFakeClaude(t)
	fake.agents = []map[string]any{listed("id-1", "storefront-1", "/launch", "idle")}
	path := fake.writeTranscript(t, "id-1", entry("/launch", "main", startedAt, "one"))
	reads := countTranscriptReads(t)
	provider := provider{cache: newDiscoveryCache()}
	provider.Sessions()

	fake.writeTranscript(t, "id-1", entry("/launch", "main", startedAt, "one"), entry("/launch", "main", startedAt, "see https://github.com/acme/storefront/pull/2"))
	grown, err := provider.Sessions()
	if err != nil {
		t.Fatal(err)
	}
	sameSizeLater := time.Now().Add(time.Hour)
	if err := os.Chtimes(path, sameSizeLater, sameSizeLater); err != nil {
		t.Fatal(err)
	}
	provider.Sessions()

	if *reads != 3 {
		t.Fatalf("reads = %d, expected 3", *reads)
	}
	if len(grown[0].PullRequests) != 1 || grown[0].PullRequests[0].Number != 2 {
		t.Fatalf("pull requests = %v, expected the one added to the transcript", grown[0].PullRequests)
	}
}

func TestSessionsLookUpARepositoryOncePerDirectory(t *testing.T) {
	fake := installFakeClaude(t)
	fake.agents = []map[string]any{listed("id-1", "storefront-1", "/checkouts/storefront", "idle")}
	fake.commonDirectories["/checkouts/storefront"] = "/checkouts/storefront/.git"
	provider := provider{cache: newDiscoveryCache()}

	provider.Sessions()
	second, _ := provider.Sessions()

	if len(fake.gitDirectories) != 1 || second[0].Repository != "storefront" {
		t.Fatalf("git ran in %v, repository = %q", fake.gitDirectories, second[0].Repository)
	}
}

func TestSessionsForgetWhatTheyCachedForSessionsThatAreNoLongerLive(t *testing.T) {
	fake := installFakeClaude(t)
	fake.agents = []map[string]any{listed("id-1", "storefront-1", "/checkouts/storefront", "idle")}
	fake.commonDirectories["/checkouts/storefront"] = "/checkouts/storefront/.git"
	fake.writeTranscript(t, "id-1", entry("/launch", "main", startedAt, "one"))
	reads := countTranscriptReads(t)
	provider := provider{cache: newDiscoveryCache()}
	live := fake.agents
	provider.Sessions()

	fake.agents = nil
	provider.Sessions()
	fake.agents = live
	provider.Sessions()

	if *reads != 2 || len(fake.gitDirectories) != 2 {
		t.Fatalf("transcript reads = %d and git runs = %d, expected 2 and 2 after the session was gone for a listing", *reads, len(fake.gitDirectories))
	}
}

// countAgentListings wraps the fake claude so that the runs of "claude agents --json" are counted.
func countAgentListings(t *testing.T) *int {
	t.Helper()
	var listings int
	original := shell.Run
	t.Cleanup(func() { shell.Run = original })
	shell.Run = func(arguments ...string) ([]byte, error) {
		listings++
		return original(arguments...)
	}
	return &listings
}

// providerWithClock is a provider that reuses listings, with a clock the test moves.
func providerWithClock() (provider, *time.Time) {
	now := time.Now()
	recent := newRecentListing()
	recent.now = func() time.Time { return now }
	return provider{cache: newDiscoveryCache(), recent: recent}, &now
}

func TestSessionsReuseTheListingMadeWithinTheListingLifetime(t *testing.T) {
	fake := installFakeClaude(t)
	fake.agents = []map[string]any{listed("id-1", "storefront-1", "/launch", "idle")}
	listings := countAgentListings(t)
	provider, now := providerWithClock()
	first, err := provider.Sessions()
	if err != nil {
		t.Fatal(err)
	}
	*now = now.Add(listingLifetime - time.Second)

	second, err := provider.Sessions()

	if err != nil || *listings != 1 {
		t.Fatalf("listings = %d, error = %v, expected 1", *listings, err)
	}
	if !reflect.DeepEqual(second, first) {
		t.Fatalf("second listing = %+v, first = %+v", second, first)
	}
}

func TestSessionsListAgainOnceTheListingLifetimeHasPassed(t *testing.T) {
	fake := installFakeClaude(t)
	fake.agents = []map[string]any{listed("id-1", "storefront-1", "/launch", "idle")}
	listings := countAgentListings(t)
	provider, now := providerWithClock()
	provider.Sessions()
	*now = now.Add(listingLifetime)

	provider.Sessions()

	if *listings != 2 {
		t.Fatalf("listings = %d, expected 2", *listings)
	}
}

func TestSendListsTheSessionsAfreshEvenWhenAListingIsReusable(t *testing.T) {
	fake := installFakeClaude(t)
	fake.agents = []map[string]any{listed("id-1", recipient.Name, "/launch", "idle")}
	listings := countAgentListings(t)
	provider, _ := providerWithClock()
	provider.relayModel = "haiku"
	provider.Sessions()

	err := provider.Send(recipient, "hello")

	if err != nil || *listings != 2 {
		t.Fatalf("listings = %d, error = %v, expected 2", *listings, err)
	}
}
