package pullrequests

import (
	"fmt"
	"strings"
	"testing"

	tea "github.com/charmbracelet/bubbletea"

	"github.com/ghmeier/pr-tui/internal/plugin"
	"github.com/ghmeier/pr-tui/internal/plugin/plugintest"
	"github.com/ghmeier/pr-tui/internal/ui"
)

func rowFor(pr PullRequest) Row {
	return Row{PullRequest: pr, Viewer: testViewer}
}

func TestReviewColumnNamesViewerAndTeamBeforeOtherReviewersUnlessNoTeamIsConfigured(t *testing.T) {
	row := rowFor(newFakeProvider().pullRequest(3))

	review := ui.PlainText(row.reviewSegments(testReviewTeam))
	withoutTeam := ui.PlainText(row.reviewSegments(""))

	if review != "you, engineering, someone-else" {
		t.Fatalf("review column = %q", review)
	}
	if withoutTeam != "you, someone-else, "+testReviewTeam {
		t.Fatalf("review column without a review team = %q", withoutTeam)
	}
}

func TestStateMarksCoverEachState(t *testing.T) {
	passing, running, failing := CIStatePassing, CIStateRunning, CIStateFailing
	type state struct {
		pr PullRequest
		ci CIState
	}
	cases := map[string]state{
		"📝 🟢":    {PullRequest{IsDraft: true}, passing},
		"✅ ♻️ 🟢": {PullRequest{ReviewDecision: ReviewDecisionApproved, InMergeQueue: true}, passing},
		"❌ 🟡":    {PullRequest{ReviewDecision: ReviewDecisionChangesRequested}, running},
		"✋ ⏩ 🟢":  {PullRequest{Author: "person", RequestedUsers: []string{testViewer}, AutoMerge: true}, passing},
		"🟢":      {PullRequest{Author: "person", RequestedUsers: []string{"someone-else"}}, passing},
		"🔴":      {PullRequest{}, failing},
		"⏩ 💥 🔴":  {PullRequest{AutoMerge: true, HasConflicts: true}, failing},
	}

	for expected, given := range cases {
		if marks := rowFor(given.pr).stateMarks(testReviewTeam, given.ci); marks != expected {
			t.Errorf("state marks = %q, expected %q", marks, expected)
		}
	}
}

func TestWaitingMarkShowsOnlyForAnotherAuthorsPullRequestRequestingTheViewerOrTheConfiguredTeam(t *testing.T) {
	cases := map[string]struct {
		pr       PullRequest
		team     string
		expected bool
	}{
		"another author requesting the review team": {PullRequest{Author: "person", RequestedTeams: []string{testReviewTeam}}, testReviewTeam, true},
		"the viewer's own pull request":             {PullRequest{Author: testViewer, RequestedTeams: []string{testReviewTeam}}, testReviewTeam, false},
		"only another team requested":               {PullRequest{Author: "person", RequestedTeams: []string{"platform-data"}}, testReviewTeam, false},
		"team requested with no review team":        {PullRequest{Author: "person", RequestedTeams: []string{testReviewTeam}}, "", false},
		"viewer requested with no review team":      {PullRequest{Author: "person", RequestedUsers: []string{testViewer}}, "", true},
	}

	for name, given := range cases {
		if awaits := given.pr.awaitsReviewFrom(testViewer, given.team); awaits != given.expected {
			t.Errorf("%s: awaits review = %v, expected %v", name, awaits, given.expected)
		}
	}
}

func TestBoardListsPullRequestsFromPeopleInTheOrderTheProviderReturnsThem(t *testing.T) {
	provider := newFakeProvider()

	model := loadedBoardWith(t, provider)

	assertShown(t, model, provider, provider.pullRequest(1), provider.pullRequest(3))
	view := view(model)
	if strings.Index(view, provider.pullRequest(1).Title) > strings.Index(view, provider.pullRequest(3).Title) {
		t.Fatalf("the pull requests are out of order:\n%s", view)
	}
}

func TestBoardHasTheColumnsOfAPullRequestInOrder(t *testing.T) {
	model := loadedBoard(t)
	plugintest.Resize(t, model, 200, 30)

	header := lineWith(t, model, "Review requested")

	last := -1
	for _, name := range []string{"Repo", "#", "Title", "Branch", "Base", "Author", "Lines", "State", "Review requested", "Updated"} {
		position := strings.Index(header, name)
		if position <= last {
			t.Fatalf("header %q has %q out of order", header, name)
		}
		last = position
	}
}

func TestBoardShowsTheRepositoryNumberAndAuthorOfEachPullRequest(t *testing.T) {
	provider := newFakeProvider()
	pr := provider.pullRequest(3)
	model := loadedBoardWith(t, provider)
	plugintest.Resize(t, model, 200, 30)

	line := lineWith(t, model, pr.Title)

	for _, expected := range []string{pr.Repository.Name, fmt.Sprint(pr.Number), pr.Author, "you, engineering, someone-else", pr.HeadBranch, pr.BaseBranch} {
		if !strings.Contains(line, expected) {
			t.Fatalf("line %q should contain %q", line, expected)
		}
	}
}

func TestAuthorColumnCutsALongAuthorNameWithAnEllipsis(t *testing.T) {
	provider := newFakeProvider()
	provider.pullRequests[0].Author = strings.Repeat("a", 30)
	pr := provider.pullRequests[0]

	line := lineWith(t, loadedBoardWith(t, provider), pr.Title)

	if !strings.Contains(line, strings.Repeat("a", 19)+"…") || strings.Contains(line, pr.Author) {
		t.Fatalf("line = %q", line)
	}
}

func TestBoardTruncatesTheTitleNotTheOtherColumnsWhenTheTerminalIsNarrow(t *testing.T) {
	provider := newFakeProvider()
	provider.pullRequests[0].Title = strings.Repeat("long title ", 30)
	model := loadedBoardWith(t, provider)

	plugintest.Resize(t, model, 100, 20)

	line := lineWith(t, model, "long title")
	if width := len([]rune(line)); width > 100 || !strings.Contains(line, provider.pullRequests[0].Author) {
		t.Fatalf("line is %d columns wide: %q", width, line)
	}
}

func loadedWithoutColumnData(t *testing.T, provider *fakeProvider) (*plugin.Model, tea.Cmd) {
	t.Helper()
	host, err := newSetup(provider).host(t)
	if err != nil {
		t.Fatal(err)
	}
	model := host.Model()
	_, fetches := model.Update(model.RefreshAll()())
	return model, fetches
}

func TestLinesAndStateColumnsAreUnknownBeforeTheirDataArrives(t *testing.T) {
	provider := newFakeProvider()

	model, fetches := loadedWithoutColumnData(t, provider)
	plugintest.Resize(t, model, 200, 30)
	before := lineWith(t, model, provider.pullRequest(1).Title)
	plugintest.Settle(t, model, fetches)
	after := lineWith(t, model, provider.pullRequest(1).Title)

	if !strings.Contains(before, "…") || strings.Contains(before, "+12") || strings.Contains(before, "🔴") {
		t.Fatalf("line before the data arrives = %q", before)
	}
	if strings.Contains(after, "…") || !strings.Contains(after, "+12 −3") || !strings.Contains(after, "📝 🔴") {
		t.Fatalf("line after the data arrives = %q", after)
	}
}

func expectedLines(provider *fakeProvider) string {
	count := provider.lineCounts[provider.pullRequest(1).URL]
	return fmt.Sprintf("+%d −%d", count.Additions, count.Deletions)
}

func TestLinesColumnStaysUnknownWhenTheProviderCannotCountLines(t *testing.T) {
	provider := newFakeProvider()
	provider.fail("LineCounts", errorForTests)
	model := loadedBoardWith(t, provider)

	failed := lineWith(t, model, provider.pullRequest(1).Title)
	other := newFakeProvider()
	uncounted := lineWith(t, loadedBoardWith(t, other), other.pullRequest(3).Title)

	if !strings.Contains(failed, "…") || strings.Contains(failed, expectedLines(provider)) {
		t.Fatalf("line = %q", failed)
	}
	if !strings.Contains(uncounted, "…") {
		t.Fatalf("line = %q", uncounted)
	}
}

func TestStateColumnShowsCIOnceLoadedAndNothingForAPullRequestWithoutChecks(t *testing.T) {
	provider := newFakeProvider()
	model := loadedBoardWith(t, provider)

	failing := lineWith(t, model, provider.pullRequest(1).Title)
	none := lineWith(t, model, provider.pullRequest(3).Title)

	if !strings.Contains(failing, "📝 🔴") || !strings.Contains(none, "✋ ⏩") || strings.Contains(none, "⏩ …") {
		t.Fatalf("lines = %q and %q", failing, none)
	}
}

func TestSlowColumnsAreFetchedOncePerRepositoryWithPullRequestsOnEachLoad(t *testing.T) {
	provider := newFakeProvider()
	model := loadedBoardWith(t, provider)

	press(t, model, "r")

	for _, source := range []Repository{storefrontRepository, billingRepository} {
		lines, states := provider.lineCountRequests[source.FullName()], provider.ciStateRequests[source.FullName()]
		if lines != 2 || states != 2 {
			t.Fatalf("%s was asked for line counts %d times and CI states %d times over two loads", source.FullName(), lines, states)
		}
	}
	for _, source := range []Repository{reportsRepository, platformRepository} {
		if lines, states := provider.lineCountRequests[source.FullName()], provider.ciStateRequests[source.FullName()]; lines != 0 || states != 0 {
			t.Fatalf("%s has no pull requests but was asked for line counts %d times and CI states %d times", source.FullName(), lines, states)
		}
	}
}

func TestReloadingOneRowFetchesTheSlowColumnsOfOnlyItsRepository(t *testing.T) {
	provider := newFakeProvider()
	model := loadedBoardWith(t, provider)
	reloaded, untouched := provider.pullRequest(1).Repository, provider.pullRequest(3).Repository

	press(t, model, "d")

	if lines, states := provider.lineCountRequests[reloaded.FullName()], provider.ciStateRequests[reloaded.FullName()]; lines != 2 || states != 2 {
		t.Fatalf("%s was asked for line counts %d times and CI states %d times", reloaded.FullName(), lines, states)
	}
	if lines, states := provider.lineCountRequests[untouched.FullName()], provider.ciStateRequests[untouched.FullName()]; lines != 1 || states != 1 {
		t.Fatalf("%s was asked for line counts %d times and CI states %d times", untouched.FullName(), lines, states)
	}
}
