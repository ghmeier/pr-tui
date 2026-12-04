package agentplans

import (
	"fmt"
	"strings"
	"testing"
	"time"

	"github.com/ghmeier/pr-tui/internal/plugin"
	"github.com/ghmeier/pr-tui/internal/plugin/plugintest"
	"github.com/ghmeier/pr-tui/plugins/pullrequests"
	"github.com/ghmeier/pr-tui/plugins/pullrequests/pullrequeststest"
)

// planFixture is a checkout named storefront with two documents linked to branches, and the
// pull requests that the column is matched against.
type planFixture struct {
	apl      *fakeApl
	checkout string
	// linked is the pull request whose head branch both documents are linked to.
	linked pullrequests.PullRequest
	// unlinked has a head branch that no document is linked to.
	unlinked pullrequests.PullRequest
	// elsewhere belongs to a repository that has no configured checkout.
	elsewhere pullrequests.PullRequest
	first     doc
	second    doc
}

func newPlanFixture(t *testing.T) planFixture {
	t.Helper()
	apl := installFakeApl(t, false)
	source := pullrequests.Repository{Owner: "acme", Name: "storefront"}
	updated := time.Date(2026, 11, 10, 12, 0, 0, 0, time.UTC)
	example := planFixture{
		apl:   apl,
		first: doc{file: "plan/sign-in.md", kind: "plan", title: "Plan the sign-in form", updated: "2026-11-12", branches: []string{"feature/sign-in"}},
		linked: pullrequests.PullRequest{
			Repository: source, Number: 1, Title: "Add the sign-in form", URL: "https://example.test/pull/1", Author: "alice", HeadBranch: "feature/sign-in", UpdatedAt: updated,
		},
		unlinked: pullrequests.PullRequest{
			Repository: source, Number: 2, Title: "Tidy the build scripts", URL: "https://example.test/pull/2", Author: "bob", HeadBranch: "chore/tidy", UpdatedAt: updated.Add(-time.Hour),
		},
		elsewhere: pullrequests.PullRequest{
			Repository: pullrequests.Repository{Owner: "acme", Name: "unconfigured"}, Number: 3, Title: "Rename the helpers", URL: "https://example.test/pull/3", Author: "carol",
			HeadBranch: "feature/sign-in", UpdatedAt: updated.Add(-2 * time.Hour),
		},
		second: doc{file: "research/passwords.md", kind: "research", title: "Research password rules", updated: "2026-11-11", branches: []string{"feature/sign-in"}},
	}
	example.checkout = apl.newCheckout(t, source.Name, example.first)
	return example
}

// withBothDocs lists the second document in the checkout too, so two documents are linked to
// the same branch.
func (example *planFixture) withBothDocs(t *testing.T) {
	t.Helper()
	example.checkout = example.apl.newCheckout(t, example.linked.Repository.Name, example.first, example.second)
}

// startedWith loads the pull request board, with the column added to it, listing the open pull
// requests, and the agent plans board for the checkouts.
func (example planFixture) startedWith(t *testing.T, open []pullrequests.PullRequest, checkouts ...string) *plugin.Model {
	t.Helper()
	return startedWithProvider(t, &pullrequeststest.Provider{Source: example.linked.Repository, Open: open}, checkouts...)
}

// servingTwoRepositories is a provider whose board lists the pull requests of both repositories.
type servingTwoRepositories struct {
	pullrequeststest.Provider
	second pullrequests.Repository
}

func (provider *servingTwoRepositories) Repositories() []pullrequests.Repository {
	return append(provider.Provider.Repositories(), provider.second)
}

func startedWithProvider(t *testing.T, provider pullrequests.Provider, checkouts ...string) *plugin.Model {
	t.Helper()
	topLevel := fmt.Sprintf("plugins = [%q, %q]\n[pull_requests]\nprovider = %q\n",
		pullrequests.BoardName, pluginName, pullrequeststest.Register(t, provider))
	model := hostWithConfiguration(t, topLevel, plugin.Registered(), checkouts).Model()
	plugintest.Start(t, model)
	plugintest.Resize(t, model, 200, 30)
	return model
}

func (example planFixture) startedWithPullRequests(t *testing.T) *plugin.Model {
	t.Helper()
	return example.startedWith(t, []pullrequests.PullRequest{example.linked, example.unlinked, example.elsewhere}, example.checkout)
}

// listingCallsIn are the calls that list documents in the directory.
func (example planFixture) listingCallsIn(directory string) []call {
	var matching []call
	for _, received := range example.apl.calls {
		if received.directory == directory && received.arguments[1] == "ls" {
			matching = append(matching, received)
		}
	}
	return matching
}

func TestPlanColumnShowsTheTitleOfTheDocumentLinkedToThePullRequestsBranch(t *testing.T) {
	example := newPlanFixture(t)

	model := example.startedWithPullRequests(t)

	if header := lineWith(model, "Review requested"); !strings.Contains(header, "Plan") {
		t.Fatalf("header = %q", header)
	}
	if line := lineWith(model, example.linked.Title); !strings.Contains(line, example.first.title) {
		t.Fatalf("line = %q, expected the title %q", line, example.first.title)
	}
}

func TestPlanColumnCutsALongTitleWithAnEllipsis(t *testing.T) {
	example := newPlanFixture(t)
	example.first.title = strings.Repeat("t", 40)
	example.checkout = example.apl.newCheckout(t, example.linked.Repository.Name, example.first)

	model := example.startedWithPullRequests(t)

	line := lineWith(model, example.linked.Title)
	if !strings.Contains(line, strings.Repeat("t", 29)+"…") || strings.Contains(line, example.first.title) {
		t.Fatalf("line = %q", line)
	}
}

func TestPlanColumnIsEmptyForAPullRequestWhoseBranchHasNoLinkedDocument(t *testing.T) {
	example := newPlanFixture(t)

	model := example.startedWithPullRequests(t)

	line := lineWith(model, example.unlinked.Title)
	if line == "" || strings.Contains(line, example.first.title) {
		t.Fatalf("line = %q, expected the pull request without a document title", line)
	}
}

func TestPlanColumnShowsTheFirstTitleAndCountsTheOtherDocumentsLinkedToTheBranch(t *testing.T) {
	example := newPlanFixture(t)
	example.withBothDocs(t)

	model := example.startedWithPullRequests(t)

	line := lineWith(model, example.linked.Title)
	if !strings.Contains(line, example.first.title+" +1") || strings.Contains(line, example.second.title) {
		t.Fatalf("line = %q, expected %q followed by +1", line, example.first.title)
	}
}

func TestPlanColumnKeepsPullRequestsOfTheSamePlanTogether(t *testing.T) {
	example := newPlanFixture(t)
	example.first.branches = []string{example.linked.HeadBranch, "feature/sign-in-validation"}
	example.checkout = example.apl.newCheckout(t, example.linked.Repository.Name, example.first)
	samePlan := example.unlinked
	samePlan.Number, samePlan.Title, samePlan.URL = 4, "Validate the sign-in form", "https://example.test/pull/4"
	samePlan.HeadBranch = "feature/sign-in-validation"
	samePlan.UpdatedAt = example.unlinked.UpdatedAt.Add(-time.Hour)

	model := example.startedWith(t, []pullrequests.PullRequest{example.linked, example.unlinked, samePlan}, example.checkout)

	first, second, third := lineIndex(model, example.linked.Title), lineIndex(model, samePlan.Title), lineIndex(model, example.unlinked.Title)
	if first < 0 || first > second || second > third {
		t.Fatalf("lines of %q, %q, %q = %d, %d, %d; expected them in that order", example.linked.Title, samePlan.Title, example.unlinked.Title, first, second, third)
	}
}

func TestPlanColumnDoesNotGroupPullRequestsOfDifferentRepositoriesThatLinkTheSameFileName(t *testing.T) {
	example := newPlanFixture(t)
	billingDoc := example.first
	billingDoc.title = "Plan the billing sign-in"
	billingRepository := pullrequests.Repository{Owner: "acme", Name: "billing"}
	billingCheckout := example.apl.newCheckout(t, billingRepository.Name, billingDoc)
	sameFileName := example.unlinked
	sameFileName.Repository, sameFileName.Number, sameFileName.Title = billingRepository, 5, "Add billing sign-in"
	sameFileName.URL, sameFileName.HeadBranch = "https://example.test/pull/5", example.linked.HeadBranch
	sameFileName.UpdatedAt = example.unlinked.UpdatedAt.Add(-time.Hour)

	provider := &servingTwoRepositories{
		Provider: pullrequeststest.Provider{Source: example.linked.Repository, Open: []pullrequests.PullRequest{example.linked, example.unlinked, sameFileName}},
		second:   billingRepository,
	}

	model := startedWithProvider(t, provider, example.checkout, billingCheckout)

	first, second, third := lineIndex(model, example.linked.Title), lineIndex(model, example.unlinked.Title), lineIndex(model, sameFileName.Title)
	if first < 0 || first > second || second > third {
		t.Fatalf("lines of %q, %q, %q = %d, %d, %d; expected them in that order", example.linked.Title, example.unlinked.Title, sameFileName.Title, first, second, third)
	}
}

func TestPlanColumnDoesNotRunAplOutsideTheConfiguredCheckouts(t *testing.T) {
	example := newPlanFixture(t)

	model := example.startedWithPullRequests(t)

	// The board hides the pull request of a repository that is not listed in its filter, so
	// the directories apl ran in are what shows the column skipped it.
	if lineWith(model, example.linked.Title) == "" {
		t.Fatalf("the board should list %q", example.linked.Title)
	}
	for _, received := range example.apl.calls {
		if received.arguments[0] == "apl" && received.directory != example.checkout {
			t.Fatalf("apl ran in %q, which is not a configured checkout", received.directory)
		}
	}
}

func TestPlanColumnListsEachCheckoutWithPullRequestsOnceAndSkipsOthers(t *testing.T) {
	example := newPlanFixture(t)
	idle := example.apl.newCheckout(t, "warehouse")

	example.startedWith(t, []pullrequests.PullRequest{example.linked}, example.checkout, idle)

	// The agent plans board lists every checkout once, and the column lists only the checkout
	// that has a pull request.
	expectedCommand := []string{"apl", "ls", "--json"}
	withPullRequest, without := example.listingCallsIn(example.checkout), example.listingCallsIn(idle)
	if len(withPullRequest) != 2 || len(without) != 1 {
		t.Fatalf("calls in %s = %v, calls in %s = %v", example.checkout, withPullRequest, idle, without)
	}
	for _, received := range append(withPullRequest, without...) {
		if strings.Join(received.arguments, " ") != strings.Join(expectedCommand, " ") {
			t.Fatalf("arguments = %v, expected %v", received.arguments, expectedCommand)
		}
	}
}

func TestPluginStartsWithoutThePlanColumnWhenPullRequestsAreNotEnabled(t *testing.T) {
	example := newPlanFixture(t)

	model := startedModel(t, example.checkout)

	if line := lineWith(model, example.first.title); line == "" {
		t.Fatalf("the board should list %q:\n%s", example.first.title, strings.Join(screenLines(model), "\n"))
	}
}
