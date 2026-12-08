package pullrequests

import (
	"encoding/json"
	"strings"
	"testing"
	"time"

	"github.com/ghmeier/pr-tui/internal/plugin/plugintest"
)

// servedBoard serves the board's tools and waits until the board has loaded every pull request of
// the provider, so that the tools see what a person would.
func (s setup) servedBoard(t *testing.T) *plugintest.ToolClient {
	t.Helper()
	s.toolAddress = plugintest.FreeAddress(t)
	host, err := s.host(t)
	if err != nil {
		t.Fatal(err)
	}
	client := plugintest.ServeTools(t, host.ToolServerURL(), host.Model())
	deadline := time.Now().Add(5 * time.Second)
	for len(listPullRequests(t, client)) < len(s.provider.pullRequests) {
		if time.Now().After(deadline) {
			t.Fatal("the board did not load")
		}
		time.Sleep(10 * time.Millisecond)
	}
	return client
}

func listPullRequests(t *testing.T, client *plugintest.ToolClient) []pullRequestSummary {
	t.Helper()
	text, failed := client.Call(t, "list_pull_requests", nil)
	var summaries []pullRequestSummary
	if err := json.Unmarshal([]byte(text), &summaries); failed || err != nil {
		t.Fatalf("list_pull_requests = %q, failed = %v, err = %v", text, failed, err)
	}
	return summaries
}

func summaryOf(t *testing.T, summaries []pullRequestSummary, pr PullRequest) pullRequestSummary {
	t.Helper()
	for _, summary := range summaries {
		if summary.URL == pr.URL {
			return summary
		}
	}
	t.Fatalf("no summary for %s in %+v", pr.URL, summaries)
	return pullRequestSummary{}
}

func TestListPullRequestsReportsEachPullRequestsFieldsAndCells(t *testing.T) {
	provider := newFakeProvider()
	pr := provider.pullRequest(3)
	client := newSetup(provider).servedBoard(t)

	summary := summaryOf(t, listPullRequests(t, client), pr)

	if summary.Repository != pr.Repository.FullName() || summary.Number != pr.Number || summary.Title != pr.Title ||
		summary.Author != pr.Author || summary.Draft != pr.IsDraft || summary.HeadBranch != pr.HeadBranch ||
		summary.BaseBranch != pr.BaseBranch || summary.AutoMerge != pr.AutoMerge || summary.Conflict != pr.HasConflicts {
		t.Fatalf("summary = %+v, pull request = %+v", summary, pr)
	}
	if strings.Join(summary.RequestedReviewers, ",") != strings.Join(pr.RequestedUsers, ",") || strings.Join(summary.RequestedTeams, ",") != strings.Join(pr.RequestedTeams, ",") {
		t.Fatalf("reviewers = %v and %v, expected %v and %v", summary.RequestedReviewers, summary.RequestedTeams, pr.RequestedUsers, pr.RequestedTeams)
	}
	if summary.Cells["Title"] != pr.Title {
		t.Fatalf("cells = %v", summary.Cells)
	}
}

func TestListPullRequestsSaysWhichPullRequestsTheViewerAuthored(t *testing.T) {
	provider := newFakeProvider()
	provider.pullRequests[1].Author = testViewer
	client := newSetup(provider).servedBoard(t)

	summaries := listPullRequests(t, client)

	if !summaryOf(t, summaries, provider.pullRequest(2)).ViewerIsAuthor {
		t.Fatal("the viewer's own pull request is not marked")
	}
	if summaryOf(t, summaries, provider.pullRequest(3)).ViewerIsAuthor {
		t.Fatal("another person's pull request is marked as the viewer's")
	}
}

func TestListPullRequestsNamesTheTierTheOrderPlacesEachIn(t *testing.T) {
	provider := newFakeProvider()
	client := newSetup(provider).withOrder("review_requested", "others").servedBoard(t)

	summaries := listPullRequests(t, client)

	if tier := summaryOf(t, summaries, provider.pullRequest(3)).Tier; tier != string(tierReviewRequested) {
		t.Fatalf("tier = %q", tier)
	}
	if tier := summaryOf(t, summaries, provider.pullRequest(1)).Tier; tier != "" {
		t.Fatalf("a draft that no listed tier fits has tier %q", tier)
	}
}

func TestListPullRequestsHasNoTierWhenNoOrderIsSet(t *testing.T) {
	provider := newFakeProvider()
	client := newSetup(provider).servedBoard(t)

	summary := summaryOf(t, listPullRequests(t, client), provider.pullRequest(3))

	if summary.Tier != "" {
		t.Fatalf("tier = %q", summary.Tier)
	}
}

func TestListPullRequestsReportsEveryTierAPullRequestIsInAndWhetherAgentsMayChangeIt(t *testing.T) {
	provider := newFakeProvider()
	provider.pullRequests[0].Author = testViewer
	client := newSetup(provider).withAgentTiers("my_drafts", "review_requested").servedBoard(t)

	summaries := listPullRequests(t, client)

	mine, others := summaryOf(t, summaries, provider.pullRequest(1)), summaryOf(t, summaries, provider.pullRequest(3))
	if strings.Join(mine.Tiers, ",") != "my_drafts" || !mine.AgentsMayChange {
		t.Fatalf("the viewer's draft = %+v", mine)
	}
	if strings.Join(others.Tiers, ",") != "review_requested,others" || !others.AgentsMayChange {
		t.Fatalf("a pull request awaiting the viewer's review = %+v", others)
	}
	if other := summaryOf(t, summaries, provider.pullRequest(2)); len(other.Tiers) == 0 || other.AgentsMayChange {
		t.Fatalf("a bot's pull request outside agent_tiers = %+v", other)
	}
}

func TestEnableAutoMergeAsksTheProviderForAPullRequestInsideAgentTiers(t *testing.T) {
	provider := newFakeProvider()
	provider.pullRequests[1].Author = testViewer
	pr := provider.pullRequest(2)
	client := newSetup(provider).servedBoard(t)

	_, failed := client.Call(t, "enable_auto_merge", map[string]any{"url": pr.URL})

	if failed {
		t.Fatal("the call failed")
	}
	assertCalls(t, provider, autoMergeCall(pr, true))
}

func TestEnableAutoMergePollsTheTimelineOnceItHasSucceeded(t *testing.T) {
	provider := newFakeProvider()
	provider.pullRequests[1].Author = testViewer
	pr := provider.pullRequest(2)
	client := newSetup(provider).servedBoard(t)
	repositories := len(provider.repositories)
	waitForTimelinePolls(t, provider, repositories)

	client.Call(t, "enable_auto_merge", map[string]any{"url": pr.URL})

	waitForTimelinePolls(t, provider, 2*repositories)
}

func TestEnableAutoMergeDoesNotPollTheTimelineWhenItFails(t *testing.T) {
	provider := newFakeProvider()
	provider.pullRequests[1].Author = testViewer
	pr := provider.pullRequest(2)
	provider.fail("SetAutoMerge", errorForTests)
	client := newSetup(provider).servedBoard(t)
	repositories := len(provider.repositories)
	waitForTimelinePolls(t, provider, repositories)

	_, failed := client.Call(t, "enable_auto_merge", map[string]any{"url": pr.URL})
	time.Sleep(100 * time.Millisecond)

	if !failed || provider.timelinePolls() != repositories {
		t.Fatalf("failed = %v, timeline polls = %d, expected %d", failed, provider.timelinePolls(), repositories)
	}
}

// waitForTimelinePolls waits until the provider was asked for the timeline of repositories that
// many times in all, because the host polls on a background goroutine.
func waitForTimelinePolls(t *testing.T, provider *fakeProvider, expected int) {
	t.Helper()
	deadline := time.Now().Add(5 * time.Second)
	for provider.timelinePolls() < expected {
		if time.Now().After(deadline) {
			t.Fatalf("timeline polls = %d, expected %d", provider.timelinePolls(), expected)
		}
		time.Sleep(10 * time.Millisecond)
	}
}

func TestEnableAutoMergeRefusesAPullRequestOutsideAgentTiersAndChangesNothing(t *testing.T) {
	provider := newFakeProvider()
	outside := provider.pullRequest(2)
	client := newSetup(provider).servedBoard(t)

	text, failed := client.Call(t, "enable_auto_merge", map[string]any{"url": outside.URL})

	if !failed || !strings.Contains(text, "#2") || !strings.Contains(text, "[pull_requests] agent_tiers does not include it") {
		t.Fatalf("text = %q, failed = %v", text, failed)
	}
	assertCalls(t, provider)
}

func TestEnableAutoMergeAcceptsAPullRequestOnceAgentTiersIncludeItsTier(t *testing.T) {
	provider := newFakeProvider()
	pr := provider.pullRequest(2)
	client := newSetup(provider).withAgentTiers("others").servedBoard(t)

	_, failed := client.Call(t, "enable_auto_merge", map[string]any{"url": pr.URL})

	if failed {
		t.Fatal("the call failed")
	}
	assertCalls(t, provider, autoMergeCall(pr, true))
}

func TestEnableAutoMergeNamesAnAddressThatIsNotOnTheBoardAndChangesNothing(t *testing.T) {
	provider := newFakeProvider()
	client := newSetup(provider).servedBoard(t)
	unknown := "https://example.test/elsewhere/99"

	text, failed := client.Call(t, "enable_auto_merge", map[string]any{"url": unknown})

	if !failed || !strings.Contains(text, unknown) {
		t.Fatalf("text = %q, failed = %v", text, failed)
	}
	assertCalls(t, provider)
}

func TestEnableAutoMergeRefusesADraftAndChangesNothing(t *testing.T) {
	provider := newFakeProvider()
	provider.pullRequests[0].Author = testViewer
	draft := provider.pullRequest(1)
	client := newSetup(provider).servedBoard(t)

	text, failed := client.Call(t, "enable_auto_merge", map[string]any{"url": draft.URL})

	if !failed || !strings.Contains(text, "draft") {
		t.Fatalf("text = %q, failed = %v", text, failed)
	}
	assertCalls(t, provider)
}

func TestPullRequestConversationReadsTheDescriptionTheConversationAndTheReviewComments(t *testing.T) {
	provider := newFakeProvider()
	pr := provider.pullRequest(1)
	provider.conversation = []ConversationEntry{
		{Author: "reviewer", Body: "Please add a test.", Created: time.Date(2026, 11, 10, 9, 0, 0, 0, time.UTC), Review: ReviewStateChangesRequested},
	}
	client := newSetup(provider).servedBoard(t)

	text, failed := client.Call(t, "pull_request_conversation", map[string]any{"url": pr.URL})

	var read conversation
	if err := json.Unmarshal([]byte(text), &read); failed || err != nil {
		t.Fatalf("text = %q, failed = %v, err = %v", text, failed, err)
	}
	if read.Title != pr.Title || read.Description != provider.description {
		t.Fatalf("title = %q, description = %q", read.Title, read.Description)
	}
	if len(read.Conversation) != 1 || read.Conversation[0].Body != provider.conversation[0].Body || read.Conversation[0].Review != "changes_requested" {
		t.Fatalf("conversation = %+v", read.Conversation)
	}
	if len(read.Comments) != len(provider.comments) || read.Comments[0].Body != provider.comments[0].Body || read.Comments[1].InReplyTo != provider.comments[1].InReplyTo {
		t.Fatalf("review comments = %+v", read.Comments)
	}
}

func TestPullRequestConversationReportsAProviderFailureAsAToolError(t *testing.T) {
	provider := newFakeProvider()
	pr := provider.pullRequest(1)
	client := newSetup(provider).servedBoard(t)
	provider.fail("Conversation", errorForTests)

	text, failed := client.Call(t, "pull_request_conversation", map[string]any{"url": pr.URL})

	if !failed || !strings.Contains(text, errorForTests.Error()) {
		t.Fatalf("text = %q, failed = %v", text, failed)
	}
}
