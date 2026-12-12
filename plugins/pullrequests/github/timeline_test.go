package github

import (
	"fmt"
	"reflect"
	"strings"
	"testing"
	"time"

	"github.com/ghmeier/pr-tui/plugins/pullrequests"
)

const cannedTimeline = `{"data": {"repository": {"pullRequests": {"nodes": [
  {"number": 7, "url": "https://example.test/storefront/7", "timelineItems": {"nodes": [
    {"__typename": "IssueComment", "id": "comment-1", "author": {"login": "renovate", "__typename": "Bot"}, "createdAt": "2026-11-10T08:00:00Z"},
    {"__typename": "IssueComment", "id": "comment-2", "author": null, "createdAt": "2026-11-10T08:30:00Z"},
    {"__typename": "ReadyForReviewEvent", "id": "ready-1", "actor": {"login": "person", "__typename": "User"}, "createdAt": "2026-11-10T10:00:00Z"},
    {"__typename": "ConvertToDraftEvent", "id": "draft-1", "actor": {"login": "person", "__typename": "User"}, "createdAt": "2026-11-10T10:05:00Z"},
    {"__typename": "ReviewRequestedEvent", "id": "request-1", "actor": {"login": "person", "__typename": "User"}, "createdAt": "2026-11-10T10:10:00Z", "requestedReviewer": {"login": "carol"}},
    {"__typename": "ReviewRequestedEvent", "id": "request-2", "actor": {"login": "person", "__typename": "User"}, "createdAt": "2026-11-10T10:10:00Z", "requestedReviewer": {"slug": "engineering"}},
    {"__typename": "AutoMergeEnabledEvent", "id": "enabled-1", "actor": {"login": "person", "__typename": "User"}, "createdAt": "2026-11-10T10:15:00Z"},
    {"__typename": "AutoMergeDisabledEvent", "id": "disabled-1", "actor": {"login": "person", "__typename": "User"}, "createdAt": "2026-11-10T10:20:00Z"},
    {"__typename": "SomethingNew", "id": "new-1"}
  ]}, "reviews": {"nodes": [
    {"id": "review-5", "author": {"login": "reviewer", "__typename": "User"}, "state": "COMMENTED", "body": "Looks fine overall.", "submittedAt": "2026-11-10T09:30:00Z"},
    {"id": "review-2", "author": {"login": "reviewer", "__typename": "User"}, "state": "PENDING", "submittedAt": null},
    {"id": "review-3", "author": {"login": "reviewer", "__typename": "User"}, "state": "DISMISSED", "submittedAt": "2026-11-10T09:10:00Z"},
    {"id": "review-1", "author": {"login": "reviewer", "__typename": "User"}, "state": "CHANGES_REQUESTED", "submittedAt": "2026-11-10T09:00:00Z"},
    {"id": "review-4", "author": {"login": "reviewer", "__typename": "User"}, "state": "COMMENTED", "body": "", "submittedAt": "2026-11-10T09:20:00Z", "comments": {"nodes": [{"replyTo": null}]}},
    {"id": "review-6", "author": {"login": "reviewer", "__typename": "User"}, "state": "COMMENTED", "body": "", "submittedAt": "2026-11-10T09:40:00Z", "comments": {"nodes": [{"replyTo": {"id": "thread-comment"}}]}}
  ]}},
  {"number": 8, "url": "https://example.test/storefront/8", "timelineItems": {"nodes": []}, "reviews": {"nodes": []}}
]}}}}`

func TestTimelineAsksForTheRepositoryUnderItsOwnOwner(t *testing.T) {
	stub := stubShell(t, cannedTimeline)

	_, err := providerFor(storefront, partners).Timeline(partners)

	if err != nil {
		t.Fatal(err)
	}
	stub.assertCommands(t, []string{
		"gh", "api", "graphql", "-f", "query=" + timelineQuery, "-f", "owner=" + partners.Owner, "-f", "name=" + partners.Name, "-F", "pageSize=100",
	})
}

func TestTimelineAsksForTheMostRecentlyUpdatedPullRequestsFirst(t *testing.T) {
	if !strings.Contains(timelineQuery, "orderBy: {field: UPDATED_AT, direction: DESC}") {
		t.Fatalf("the query does not order the pull requests by their update:\n%s", timelineQuery)
	}
}

func TestTimelineTranslatesEachKindOfItemWithItsActorAndSubject(t *testing.T) {
	stubShell(t, cannedTimeline)

	items, err := providerFor(storefront).Timeline(storefront)

	if err != nil {
		t.Fatal(err)
	}
	at := func(hour, minute int) time.Time { return time.Date(2026, 11, 10, hour, minute, 0, 0, time.UTC) }
	common := func(id string, kind pullrequests.TimelineKind, actor string, when time.Time) pullrequests.TimelineItem {
		return pullrequests.TimelineItem{
			ID: id, PullRequest: "https://example.test/storefront/7", Repository: storefront, Number: 7,
			Kind: kind, Actor: actor, Time: when,
		}
	}
	bot := common("comment-1", pullrequests.TimelineComment, "renovate", at(8, 0))
	bot.ActorIsBot = true
	review := common("review-1", pullrequests.TimelineReview, "reviewer", at(9, 0))
	review.Review = pullrequests.ReviewStateChangesRequested
	spoken := common("review-5", pullrequests.TimelineReview, "reviewer", at(9, 30))
	spoken.Review = pullrequests.ReviewStateCommented
	reply := common("review-6", pullrequests.TimelineDiffReply, "reviewer", at(9, 40))
	person := common("request-1", pullrequests.TimelineReviewRequested, "person", at(10, 10))
	person.Subject = "carol"
	team := common("request-2", pullrequests.TimelineReviewRequested, "person", at(10, 10))
	team.Subject = "engineering"
	expected := []pullrequests.TimelineItem{
		bot,
		common("comment-2", pullrequests.TimelineComment, "ghost", at(8, 30)),
		review,
		common("review-4", pullrequests.TimelineDiffComment, "reviewer", at(9, 20)),
		spoken,
		reply,
		common("ready-1", pullrequests.TimelineReadyForReview, "person", at(10, 0)),
		common("draft-1", pullrequests.TimelineConvertedToDraft, "person", at(10, 5)),
		person,
		team,
		common("enabled-1", pullrequests.TimelineAutoMergeEnabled, "person", at(10, 15)),
		common("disabled-1", pullrequests.TimelineAutoMergeDisabled, "person", at(10, 20)),
	}
	if !reflect.DeepEqual(items, expected) {
		t.Fatalf("items = %+v\nexpected %+v", items, expected)
	}
}

func TestTimelineListsTheTimelineItemsAndReviewsOfAPullRequestInTimeOrder(t *testing.T) {
	stubShell(t, cannedTimeline)

	items, err := providerFor(storefront).Timeline(storefront)

	if err != nil {
		t.Fatal(err)
	}
	for index := 1; index < len(items); index++ {
		if items[index].Time.Before(items[index-1].Time) {
			t.Errorf("item %q at %v comes after item %q at %v", items[index].ID, items[index].Time, items[index-1].ID, items[index-1].Time)
		}
	}
}

func TestTimelineLeavesOutReviewsThatWereNotSubmittedAndItemsOfUnknownTypes(t *testing.T) {
	stubShell(t, cannedTimeline)

	items, err := providerFor(storefront).Timeline(storefront)

	if err != nil {
		t.Fatal(err)
	}
	for _, item := range items {
		if item.ID == "review-2" || item.ID == "review-3" || item.ID == "new-1" {
			t.Errorf("item %q was listed", item.ID)
		}
	}
}

func TestTimelineReturnsTheFailureOfGh(t *testing.T) {
	stubShellWith(t, func([]string) ([]byte, error) { return nil, errorFromGh })

	_, err := providerFor(storefront).Timeline(storefront)

	if err != errorFromGh {
		t.Fatalf("err = %v", err)
	}
}

// boardResponseWithOpenPullRequests answers the board's query with the given number of open pull
// requests in each repository.
func boardResponseWithOpenPullRequests(repositories, count int) string {
	nodes := strings.TrimSuffix(strings.Repeat(`{"number": 1},`, count), ",")
	response := `{"data": {"viewer": {"login": "person"}`
	for index := 0; index < repositories; index++ {
		response += fmt.Sprintf(`, "repository%d": {"pullRequests": {"nodes": [%s]}}`, index, nodes)
	}
	return response + "}}"
}

func timelinePageSizeAfterLoading(t *testing.T, openPullRequests int) string {
	t.Helper()
	stub := stubShell(t, boardResponseWithOpenPullRequests(2, openPullRequests))
	github := providerFor(storefront, partners)
	if _, _, err := github.PullRequests(); err != nil {
		t.Fatal(err)
	}
	stub.respond = func([]string) ([]byte, error) { return []byte(cannedTimeline), nil }
	stub.commands = nil

	if _, err := github.Timeline(partners); err != nil {
		t.Fatal(err)
	}

	command := stub.commands[0]
	return command[len(command)-1]
}

func TestTimelineAsksForTheOpenPullRequestCountPlusAMarginOnceTheBoardHasLoaded(t *testing.T) {
	pageSize := timelinePageSizeAfterLoading(t, 25)

	if expected := fmt.Sprintf("pageSize=%d", 25+openPullRequestCountMargin); pageSize != expected {
		t.Fatalf("page size argument = %q, expected %q", pageSize, expected)
	}
}

func TestTimelineAsksForAtLeastTheSmallestPageForARepositoryWithFewPullRequests(t *testing.T) {
	pageSize := timelinePageSizeAfterLoading(t, 1)

	if expected := fmt.Sprintf("pageSize=%d", smallestTimelinePage); pageSize != expected {
		t.Fatalf("page size argument = %q, expected %q", pageSize, expected)
	}
}

func TestTimelineAsksForAtMostTheLargestPageForARepositoryAtTheBoardLimit(t *testing.T) {
	pageSize := timelinePageSizeAfterLoading(t, 100)

	if expected := fmt.Sprintf("pageSize=%d", largestTimelinePage); pageSize != expected {
		t.Fatalf("page size argument = %q, expected %q", pageSize, expected)
	}
}

func TestTimelineQueryTakesItsPageSizeFromAVariable(t *testing.T) {
	if !strings.Contains(timelineQuery, "first: $pageSize") {
		t.Fatalf("the query does not page by the pageSize variable:\n%s", timelineQuery)
	}
}
