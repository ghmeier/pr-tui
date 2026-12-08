package pullrequests

import (
	"slices"
	"strings"
	"testing"

	"github.com/ghmeier/pr-tui/internal/plugin"
)

func eventPullRequest(change func(*PullRequest)) PullRequest {
	pullRequest := PullRequest{
		Repository: Repository{Owner: "acme", Name: "storefront"},
		Number:     12,
		Title:      "Fix the cart",
		URL:        "https://example.test/acme/storefront/pull/12",
	}
	if change != nil {
		change(&pullRequest)
	}
	return pullRequest
}

func eventKinds(events []plugin.Event) []string {
	var kinds []string
	for _, event := range events {
		kinds = append(kinds, event.Kind)
	}
	return kinds
}

func TestPullRequestChangesReportsWhatDiffersBetweenTwoVersionsOfAPullRequest(t *testing.T) {
	tests := []struct {
		name     string
		previous func(*PullRequest)
		current  func(*PullRequest)
		expected []string
	}{
		{"approval", nil, func(pullRequest *PullRequest) { pullRequest.ReviewDecision = ReviewDecisionApproved }, []string{EventApproved}},
		{"requested changes", func(pullRequest *PullRequest) { pullRequest.ReviewDecision = ReviewDecisionApproved },
			func(pullRequest *PullRequest) { pullRequest.ReviewDecision = ReviewDecisionChangesRequested }, []string{EventChangesRequested}},
		{"review decision cleared", func(pullRequest *PullRequest) { pullRequest.ReviewDecision = ReviewDecisionApproved }, nil, nil},
		{"new conflict", nil, func(pullRequest *PullRequest) { pullRequest.HasConflicts = true }, []string{EventConflict}},
		{"conflict resolved", func(pullRequest *PullRequest) { pullRequest.HasConflicts = true }, nil, []string{EventConflictResolved}},
		{"several at once", nil, func(pullRequest *PullRequest) {
			pullRequest.ReviewDecision = ReviewDecisionApproved
			pullRequest.HasConflicts = true
		},
			[]string{EventApproved, EventConflict}},
		{"nothing", nil, nil, nil},
		{"title edited", nil, func(pullRequest *PullRequest) { pullRequest.Title = "Fix the cart total" }, nil},
	}
	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			previous, current := Row{PullRequest: eventPullRequest(test.previous)}, Row{PullRequest: eventPullRequest(test.current)}

			events := pullRequestChanges(previous, current)

			if kinds := eventKinds(events); !slices.Equal(kinds, test.expected) {
				t.Fatalf("kinds = %v, expected %v", kinds, test.expected)
			}
		})
	}
}

func TestPullRequestChangesReportsANewPullRequestAsOpenedAndARemovedOneAsLeft(t *testing.T) {
	row := Row{PullRequest: eventPullRequest(nil)}

	opened, left := pullRequestChanges(nil, row), pullRequestChanges(row, nil)

	if kinds := eventKinds(opened); !slices.Equal(kinds, []string{EventOpened}) {
		t.Fatalf("opened kinds = %v", kinds)
	}
	if kinds := eventKinds(left); !slices.Equal(kinds, []string{EventLeft}) {
		t.Fatalf("left kinds = %v", kinds)
	}
}

func TestPullRequestChangesSummaryNamesThePullRequestAndRowKey(t *testing.T) {
	previous := Row{PullRequest: eventPullRequest(nil)}
	current := Row{PullRequest: eventPullRequest(func(pullRequest *PullRequest) { pullRequest.HasConflicts = true })}

	events := pullRequestChanges(previous, current)

	if events[0].RowKey != current.Key() || !strings.HasPrefix(events[0].Summary, current.PullRequest.Label()+": ") || events[0].Board != BoardName {
		t.Fatalf("event = %+v", events[0])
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

	if events[0].RowKey != row.Key() || events[0].Summary != row.PullRequest.Label()+": CI failed" {
		t.Fatalf("event = %+v", events[0])
	}
}

func TestPullRequestChangesReportsNewCommitsOnlyWhenTheHeadCommitChanged(t *testing.T) {
	withHead := func(commit string) func(*PullRequest) {
		return func(pullRequest *PullRequest) { pullRequest.HeadCommit = commit }
	}
	previous := Row{PullRequest: eventPullRequest(withHead("first"))}

	pushed := pullRequestChanges(previous, Row{PullRequest: eventPullRequest(withHead("second"))})
	unchanged := pullRequestChanges(previous, Row{PullRequest: eventPullRequest(withHead("first"))})

	if kinds := eventKinds(pushed); !slices.Equal(kinds, []string{EventPushed}) {
		t.Fatalf("pushed kinds = %v", kinds)
	}
	if len(unchanged) != 0 {
		t.Fatalf("unchanged events = %+v", unchanged)
	}
}
