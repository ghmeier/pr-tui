package pullrequests

import (
	"slices"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/ghmeier/pr-tui/internal/plugin"
)

func reviewerMenu(model *plugin.Model) []string {
	var options []string
	inMenu := false
	for _, line := range strings.Split(view(model), "\n") {
		switch {
		case strings.Contains(line, "Request review on"):
			inMenu = true
		case strings.Contains(line, "enter pick"):
			return options
		case inMenu:
			text := strings.Trim(line, " │▌")
			if text != "" {
				options = append(options, text)
			}
		}
	}
	return options
}

func teamOptionOf(team string) string { return team + " (team)" }

func TestReviewMenuListsTheTeamThenItsMembersSortedWithoutTheAuthorOrThoseAlreadyRequested(t *testing.T) {
	provider := newFakeProvider()
	provider.pullRequests[0].RequestedUsers = []string{"bob"}
	model := loadedBoardWith(t, provider)

	press(t, model, "t")

	expected := []string{teamOptionOf(testReviewTeam), "alice", "someone-else", testViewer}
	if options := reviewerMenu(model); !slices.Equal(options, expected) {
		t.Fatalf("options = %v, expected %v", options, expected)
	}

	withoutTeam := []string{"alice", "bob", "someone-else", testViewer}
	requested := newFakeProvider()
	requested.pullRequests[0].RequestedTeams = []string{testReviewTeam}
	requestedModel := loadedBoardWith(t, requested)

	press(t, requestedModel, "t")

	if options := reviewerMenu(requestedModel); !slices.Equal(options, withoutTeam) {
		t.Fatalf("options with the team requested = %v, expected %v", options, withoutTeam)
	}
}

func TestReviewKeyIsHiddenAndDoesNothingWhenTheTeamAndEveryMemberAreRequested(t *testing.T) {
	provider := newFakeProvider()
	provider.pullRequests[2].RequestedUsers = []string{"alice", "bob", testViewer, "someone-else"}
	model := loadedBoardWith(t, provider)
	press(t, model, "down", "down")

	press(t, model, "t")

	if help := helpLine(model); strings.Contains(help, "request") {
		t.Fatalf("help = %q", help)
	}
	if options := reviewerMenu(model); len(options) != 0 {
		t.Fatalf("options = %v", options)
	}
	assertCalls(t, provider)
}

func TestPickingAPersonRequestsReviewFromThem(t *testing.T) {
	provider := newFakeProvider()
	model := loadedBoardWith(t, provider)

	press(t, model, "down", "t", "b", "o", "enter")

	assertCalls(t, provider, personReviewCall(provider.pullRequest(3), "bob"))
}

func TestPickingTheTeamRequestsReviewFromTheTeam(t *testing.T) {
	provider := newFakeProvider()
	provider.pullRequests[2].RequestedTeams = nil
	model := loadedBoardWith(t, provider)

	press(t, model, "down", "t", "enter")

	assertCalls(t, provider, teamReviewCall(provider.pullRequest(3)))
}

func TestPickingAPersonOnADraftMarksItReadyFirst(t *testing.T) {
	provider := newFakeProvider()
	model := loadedBoardWith(t, provider)

	press(t, model, "t", "down", "enter")

	draft := provider.pullRequest(1)
	assertCalls(t, provider, draftCall(draft, false), personReviewCall(draft, "alice"))
}

func TestMembersAreListedOncePerOwnerNotOncePerRepository(t *testing.T) {
	provider := newFakeProvider()

	loadedBoardWith(t, provider)

	if requests := provider.memberRequestsFor(storefrontRepository.Owner); requests != 1 {
		t.Fatalf("members were requested %d times for %s", requests, storefrontRepository.Owner)
	}
}

func TestMembersAreNotListedWithoutAReviewTeam(t *testing.T) {
	provider := newFakeProvider()
	provider.reviewTeam = ""

	loadedBoardWith(t, provider)

	if requests := provider.memberRequestsFor(storefrontRepository.Owner); requests != 0 {
		t.Fatalf("members were requested %d times", requests)
	}
}

func TestFailingToListMembersStillLoadsThePullRequestsAndOffersTheTeam(t *testing.T) {
	provider := newFakeProvider()
	provider.fail("TeamMembers", errorForTests)
	model := loadedBoardWith(t, provider)

	press(t, model, "t")

	if !strings.Contains(view(model), provider.pullRequest(1).Title) {
		t.Fatalf("the pull requests did not load:\n%s", view(model))
	}
	if options := reviewerMenu(model); !slices.Equal(options, []string{teamOptionOf(testReviewTeam)}) {
		t.Fatalf("options = %v", options)
	}
}

func TestReloadedRowKeepsTheTeamMembersOfThePreviousRow(t *testing.T) {
	provider := newFakeProvider()
	model := loadedBoardWith(t, provider)

	press(t, model, "d", "t")

	if options := reviewerMenu(model); !slices.Contains(options, "alice") {
		t.Fatalf("options = %v", options)
	}
}

type steppedClock struct {
	mutex sync.Mutex
	time  time.Time
}

func (clock *steppedClock) now() time.Time {
	clock.mutex.Lock()
	defer clock.mutex.Unlock()
	return clock.time
}

func (clock *steppedClock) advance(duration time.Duration) {
	clock.mutex.Lock()
	defer clock.mutex.Unlock()
	clock.time = clock.time.Add(duration)
}

func TestMembersAreNotListedAgainOnARefreshWithinTheirLifetime(t *testing.T) {
	provider := newFakeProvider()
	clock := &steppedClock{time: time.Date(2026, 11, 10, 9, 0, 0, 0, time.UTC)}
	model := newSetup(provider).withClock(clock.now).started(t)

	clock.advance(teamMemberLifetime - time.Minute)
	press(t, model, "r")

	if requests := provider.memberRequestsFor(storefrontRepository.Owner); requests != 1 {
		t.Fatalf("members were requested %d times for %s", requests, storefrontRepository.Owner)
	}
}

func TestMembersAreListedAgainOnceTheirLifetimeHasPassed(t *testing.T) {
	provider := newFakeProvider()
	clock := &steppedClock{time: time.Date(2026, 11, 10, 9, 0, 0, 0, time.UTC)}
	model := newSetup(provider).withClock(clock.now).started(t)

	clock.advance(teamMemberLifetime)
	press(t, model, "r")

	if requests := provider.memberRequestsFor(storefrontRepository.Owner); requests != 2 {
		t.Fatalf("members were requested %d times for %s", requests, storefrontRepository.Owner)
	}
}

func TestMembersThatFailedToListAreRequestedAgainOnlyOnceTheirLifetimeHasPassed(t *testing.T) {
	provider := newFakeProvider()
	provider.fail("TeamMembers", errorForTests)
	clock := &steppedClock{time: time.Date(2026, 11, 10, 9, 0, 0, 0, time.UTC)}
	model := newSetup(provider).withClock(clock.now).started(t)

	clock.advance(teamMemberLifetime - time.Minute)
	press(t, model, "r")

	if requests := provider.memberRequestsFor(storefrontRepository.Owner); requests != 1 {
		t.Fatalf("members were requested %d times for %s within their lifetime", requests, storefrontRepository.Owner)
	}

	clock.advance(time.Minute)
	press(t, model, "r")

	if requests := provider.memberRequestsFor(storefrontRepository.Owner); requests != 2 {
		t.Fatalf("members were requested %d times for %s after their lifetime", requests, storefrontRepository.Owner)
	}
}
