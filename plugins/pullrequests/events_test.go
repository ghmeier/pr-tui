package pullrequests

import (
	"slices"
	"strings"
	"testing"

	"github.com/ghmeier/pr-tui/internal/plugin"
)

func eventPullRequest(change func(*PullRequest)) PullRequest {
	pr := PullRequest{
		Repository: Repository{Owner: "acme", Name: "storefront"},
		Number:     12,
		Title:      "Fix the cart",
		URL:        "https://example.test/acme/storefront/pull/12",
	}
	if change != nil {
		change(&pr)
	}
	return pr
}

func eventKinds(events []plugin.Event) []string {
	var kinds []string
	for _, event := range events {
		kinds = append(kinds, event.Kind)
	}
	return kinds
}

func TestChangesReportsWhatDiffersBetweenTwoVersionsOfAPullRequest(t *testing.T) {
	tests := []struct {
		name     string
		previous func(*PullRequest)
		current  func(*PullRequest)
		expected []string
	}{
		{"approval", nil, func(pr *PullRequest) { pr.ReviewDecision = ReviewDecisionApproved }, []string{EventApproved}},
		{"requested changes", func(pr *PullRequest) { pr.ReviewDecision = ReviewDecisionApproved },
			func(pr *PullRequest) { pr.ReviewDecision = ReviewDecisionChangesRequested }, []string{EventChangesRequested}},
		{"review decision cleared", func(pr *PullRequest) { pr.ReviewDecision = ReviewDecisionApproved }, nil, nil},
		{"new conflict", nil, func(pr *PullRequest) { pr.HasConflicts = true }, []string{EventConflict}},
		{"conflict resolved", func(pr *PullRequest) { pr.HasConflicts = true }, nil, []string{EventConflictResolved}},
		{"ready for review", func(pr *PullRequest) { pr.IsDraft = true }, nil, []string{EventReadyForReview}},
		{"converted to draft", nil, func(pr *PullRequest) { pr.IsDraft = true }, []string{EventConvertedToDraft}},
		{"person requested", nil, func(pr *PullRequest) { pr.RequestedUsers = []string{"alice"} }, []string{EventReviewRequested}},
		{"team requested", nil, func(pr *PullRequest) { pr.RequestedTeams = []string{"platform"} }, []string{EventReviewRequested}},
		{"request already there", func(pr *PullRequest) { pr.RequestedUsers = []string{"alice"} },
			func(pr *PullRequest) { pr.RequestedUsers = []string{"alice"} }, nil},
		{"request withdrawn", func(pr *PullRequest) { pr.RequestedUsers = []string{"alice"} }, nil, nil},
		{"auto-merge enabled", nil, func(pr *PullRequest) { pr.AutoMerge = true }, []string{EventAutoMergeEnabled}},
		{"auto-merge disabled", func(pr *PullRequest) { pr.AutoMerge = true }, nil, []string{EventAutoMergeDisabled}},
		{"several at once", nil, func(pr *PullRequest) { pr.ReviewDecision = ReviewDecisionApproved; pr.AutoMerge = true },
			[]string{EventApproved, EventAutoMergeEnabled}},
		{"nothing", nil, nil, nil},
		{"title edited", nil, func(pr *PullRequest) { pr.Title = "Fix the cart total" }, nil},
	}
	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			previous, current := Row{PullRequest: eventPullRequest(test.previous)}, Row{PullRequest: eventPullRequest(test.current)}

			events := changes(previous, current)

			if kinds := eventKinds(events); !slices.Equal(kinds, test.expected) {
				t.Fatalf("kinds = %v, expected %v", kinds, test.expected)
			}
		})
	}
}

func TestChangesReportsANewPullRequestAsOpenedAndARemovedOneAsLeft(t *testing.T) {
	row := Row{PullRequest: eventPullRequest(nil)}

	opened, left := changes(nil, row), changes(row, nil)

	if kinds := eventKinds(opened); !slices.Equal(kinds, []string{EventOpened}) {
		t.Fatalf("opened kinds = %v", kinds)
	}
	if kinds := eventKinds(left); !slices.Equal(kinds, []string{EventLeft}) {
		t.Fatalf("left kinds = %v", kinds)
	}
}

func TestChangesSummaryNamesThePullRequestAndRowKey(t *testing.T) {
	previous := Row{PullRequest: eventPullRequest(nil)}
	current := Row{PullRequest: eventPullRequest(func(pr *PullRequest) { pr.HasConflicts = true })}

	events := changes(previous, current)

	if events[0].RowKey != current.Key() || !strings.HasPrefix(events[0].Summary, current.PullRequest.label()+": ") || events[0].Board != BoardName {
		t.Fatalf("event = %+v", events[0])
	}
}

func TestReviewRequestedSummaryNamesWhoWasAsked(t *testing.T) {
	previous := Row{PullRequest: eventPullRequest(nil)}
	current := Row{PullRequest: eventPullRequest(func(pr *PullRequest) { pr.RequestedUsers = []string{"alice"} })}

	events := changes(previous, current)

	if !strings.Contains(events[0].Summary, "alice") {
		t.Fatalf("summary = %q", events[0].Summary)
	}
}

func TestCIStateChangesReportsFailingAndPassingOnly(t *testing.T) {
	row := Row{PullRequest: eventPullRequest(nil)}
	tests := []struct {
		name              string
		previous, current CIState
		expected          []string
	}{
		{"started failing", CIStateRunning, CIStateFailing, []string{EventCIFailed}},
		{"started passing", CIStateFailing, CIStatePassing, []string{EventCIPassed}},
		{"started running", CIStatePassing, CIStateRunning, nil},
		{"still failing", CIStateFailing, CIStateFailing, nil},
	}
	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			events := ciStateChanges(row, test.previous, test.current)

			if kinds := eventKinds(events); !slices.Equal(kinds, test.expected) {
				t.Fatalf("kinds = %v, expected %v", kinds, test.expected)
			}
		})
	}
}

func TestCIStateChangesSummaryNamesThePullRequest(t *testing.T) {
	row := Row{PullRequest: eventPullRequest(nil)}

	events := ciStateChanges(row, CIStateRunning, CIStateFailing)

	if events[0].RowKey != row.Key() || events[0].Summary != row.PullRequest.label()+": CI failed" {
		t.Fatalf("event = %+v", events[0])
	}
}
