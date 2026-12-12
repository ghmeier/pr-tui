package pullrequests

import (
	"fmt"
	"slices"
	"strings"
	"testing"
	"time"
)

// orderFixtureTime is the update time of a pull request that changed at that hour of the day.
func orderFixtureTime(hour int) time.Time { return time.Date(2026, 11, 10, hour, 0, 0, 0, time.UTC) }

// orderedPullRequest is a ready pull request from someone else in the storefront repository, to
// which a test applies the changes that put it in a tier.
func orderedPullRequest(number, hour int, change func(*PullRequest)) PullRequest {
	pr := PullRequest{
		Repository: storefrontRepository, Number: number, Title: fmt.Sprintf("Pull request %d", number),
		URL: fmt.Sprintf("https://example.test/storefront/%d", number), Author: "someone", BaseBranch: "main",
		HeadBranch: fmt.Sprintf("branch-%d", number), UpdatedAt: orderFixtureTime(hour),
	}
	if change != nil {
		change(&pr)
	}
	return pr
}

// shownTitles are the titles of the provider's pull requests in the order the board lists them.
func shownTitles(t *testing.T, provider *fakeProvider, order ...string) []string {
	t.Helper()
	model := newSetup(provider).withOrder(order...).started(t)
	screen := view(model)
	var titles []string
	for _, pr := range provider.pullRequests {
		if !strings.Contains(screen, pr.Title) {
			t.Fatalf("%q is not shown:\n%s", pr.Title, screen)
		}
		titles = append(titles, pr.Title)
	}
	slices.SortFunc(titles, func(first, second string) int { return strings.Index(screen, first) - strings.Index(screen, second) })
	return titles
}

func titlesOf(pullRequests ...PullRequest) []string {
	var titles []string
	for _, pr := range pullRequests {
		titles = append(titles, pr.Title)
	}
	return titles
}

func providerWith(pullRequests ...PullRequest) *fakeProvider {
	provider := newFakeProvider()
	provider.pullRequests = pullRequests
	return provider
}

func TestTierMatchesTheRowsItDescribes(t *testing.T) {
	mine := func(pr *PullRequest) { pr.Author = testViewer }
	cases := []struct {
		name    string
		tier    tier
		change  func(*PullRequest)
		matches bool
	}{
		{"my draft is a draft of mine", tierMyDrafts, func(pr *PullRequest) { mine(pr); pr.IsDraft = true }, true},
		{"someone's draft is not my draft", tierMyDrafts, func(pr *PullRequest) { pr.IsDraft = true }, false},
		{"my ready pull request is not my draft", tierMyDrafts, mine, false},
		{"my ready pull request without a decision awaits review", tierMyAwaitingReview, mine, true},
		{"my approved pull request is not awaiting review", tierMyAwaitingReview, func(pr *PullRequest) { mine(pr); pr.ReviewDecision = ReviewDecisionApproved }, false},
		{"my draft is not awaiting review", tierMyAwaitingReview, func(pr *PullRequest) { mine(pr); pr.IsDraft = true }, false},
		{"my approved pull request is reviewed", tierMyReviewed, func(pr *PullRequest) { mine(pr); pr.ReviewDecision = ReviewDecisionApproved }, true},
		{"my pull request with changes requested is reviewed", tierMyReviewed, func(pr *PullRequest) { mine(pr); pr.ReviewDecision = ReviewDecisionChangesRequested }, true},
		{"my pull request without a decision is not reviewed", tierMyReviewed, mine, false},
		{"someone's ready pull request with a person requested is a review request", tierReviewRequested, func(pr *PullRequest) { pr.RequestedUsers = []string{"anyone"} }, true},
		{"someone's ready pull request with a team requested is a review request", tierReviewRequested, func(pr *PullRequest) { pr.RequestedTeams = []string{"engineering"} }, true},
		{"someone's ready pull request without a request is not a review request", tierReviewRequested, nil, false},
		{"someone's draft with a request is not a review request", tierReviewRequested, func(pr *PullRequest) { pr.IsDraft = true; pr.RequestedUsers = []string{"anyone"} }, false},
		{"someone's ready pull request is among the others", tierOthers, nil, true},
		{"my ready pull request is not among the others", tierOthers, mine, false},
		{"someone's draft is not among the others", tierOthers, func(pr *PullRequest) { pr.IsDraft = true }, false},
		{"someone's draft is among the others' drafts", tierOthersDrafts, func(pr *PullRequest) { pr.IsDraft = true }, true},
		{"my draft is not among the others' drafts", tierOthersDrafts, func(pr *PullRequest) { mine(pr); pr.IsDraft = true }, false},
	}

	for _, example := range cases {
		row := Row{PullRequest: orderedPullRequest(1, 1, example.change), Viewer: testViewer}

		if actual := example.tier.matches(row); actual != example.matches {
			t.Errorf("%s: matches = %v, expected %v", example.name, actual, example.matches)
		}
	}
}

func TestBoardListsTiersInTheConfiguredOrderAndUnlistedPullRequestsLast(t *testing.T) {
	myDraft := orderedPullRequest(1, 5, func(pr *PullRequest) { pr.Author = testViewer; pr.IsDraft = true })
	plain := orderedPullRequest(2, 4, nil)
	requested := orderedPullRequest(3, 3, func(pr *PullRequest) { pr.RequestedUsers = []string{testViewer} })
	othersDraft := orderedPullRequest(4, 6, func(pr *PullRequest) { pr.IsDraft = true })
	provider := providerWith(myDraft, plain, requested, othersDraft)

	titles := shownTitles(t, provider, string(tierReviewRequested), string(tierOthers))

	if expected := titlesOf(requested, plain, othersDraft, myDraft); !slices.Equal(titles, expected) {
		t.Fatalf("shown = %v, expected %v", titles, expected)
	}
}

func TestBoardPlacesAPullRequestInTheFirstListedTierThatMatchesIt(t *testing.T) {
	newestPlain := orderedPullRequest(1, 6, nil)
	requested := orderedPullRequest(2, 5, func(pr *PullRequest) { pr.RequestedUsers = []string{testViewer} })
	oldestPlain := orderedPullRequest(3, 4, nil)
	provider := providerWith(newestPlain, requested, oldestPlain)

	titles := shownTitles(t, provider, string(tierOthers), string(tierReviewRequested))

	if expected := titlesOf(newestPlain, requested, oldestPlain); !slices.Equal(titles, expected) {
		t.Fatalf("shown = %v, expected %v", titles, expected)
	}
}

func TestBoardListsPullRequestsByLastUpdateWhenNoOrderIsConfigured(t *testing.T) {
	oldest := orderedPullRequest(1, 1, nil)
	newest := orderedPullRequest(2, 3, func(pr *PullRequest) { pr.Author = testViewer })
	middle := orderedPullRequest(3, 2, nil)
	provider := providerWith(oldest, newest, middle)

	titles := shownTitles(t, provider)

	if expected := titlesOf(newest, middle, oldest); !slices.Equal(titles, expected) {
		t.Fatalf("shown = %v, expected %v", titles, expected)
	}
}

func TestBoardListsAStackedPullRequestAfterItsParentEvenWhenItWasUpdatedMoreRecently(t *testing.T) {
	parent := orderedPullRequest(1, 1, nil)
	child := orderedPullRequest(2, 3, func(pr *PullRequest) { pr.BaseBranch = parent.HeadBranch })
	grandchild := orderedPullRequest(3, 4, func(pr *PullRequest) { pr.BaseBranch = child.HeadBranch })
	unrelated := orderedPullRequest(4, 2, nil)
	provider := providerWith(grandchild, child, unrelated, parent)

	titles := shownTitles(t, provider)

	if expected := titlesOf(unrelated, parent, child, grandchild); !slices.Equal(titles, expected) {
		t.Fatalf("shown = %v, expected %v", titles, expected)
	}
}

func TestBoardDoesNotStackPullRequestsOfDifferentRepositories(t *testing.T) {
	parent := orderedPullRequest(1, 1, nil)
	elsewhere := orderedPullRequest(2, 3, func(pr *PullRequest) { pr.Repository = billingRepository; pr.BaseBranch = parent.HeadBranch })
	provider := providerWith(parent, elsewhere)

	titles := shownTitles(t, provider)

	if expected := titlesOf(elsewhere, parent); !slices.Equal(titles, expected) {
		t.Fatalf("shown = %v, expected %v", titles, expected)
	}
}

func TestBoardDoesNotStackPullRequestsOnABranchOfAnotherRepositoryWithTheSameName(t *testing.T) {
	fromAFork := orderedPullRequest(1, 1, func(pr *PullRequest) { pr.HeadBranch, pr.HeadInAnotherRepository = "main", true })
	basedOnMain := orderedPullRequest(2, 3, func(pr *PullRequest) { pr.BaseBranch = fromAFork.HeadBranch })
	provider := providerWith(fromAFork, basedOnMain)

	titles := shownTitles(t, provider)

	if expected := titlesOf(basedOnMain, fromAFork); !slices.Equal(titles, expected) {
		t.Fatalf("shown = %v, expected %v", titles, expected)
	}
}

func TestBoardStillListsPullRequestsWhoseBranchesFormALoop(t *testing.T) {
	first := orderedPullRequest(1, 2, func(pr *PullRequest) { pr.HeadBranch, pr.BaseBranch = "a", "b" })
	second := orderedPullRequest(2, 1, func(pr *PullRequest) { pr.HeadBranch, pr.BaseBranch = "b", "a" })
	provider := providerWith(second, first)

	titles := shownTitles(t, provider)

	if expected := titlesOf(first, second); !slices.Equal(titles, expected) {
		t.Fatalf("shown = %v, expected %v", titles, expected)
	}
}
