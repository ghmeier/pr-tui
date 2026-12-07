package pullrequests

import (
	"slices"
	"strings"
	"testing"
	"time"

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
		{"ready for review", func(pullRequest *PullRequest) { pullRequest.IsDraft = true }, nil, []string{EventReadyForReview}},
		{"converted to draft", nil, func(pullRequest *PullRequest) { pullRequest.IsDraft = true }, []string{EventConvertedToDraft}},
		{"person requested", nil, func(pullRequest *PullRequest) { pullRequest.RequestedUsers = []string{"alice"} }, []string{EventReviewRequested}},
		{"team requested", nil, func(pullRequest *PullRequest) { pullRequest.RequestedTeams = []string{"platform"} }, []string{EventReviewRequested}},
		{"request already there", func(pullRequest *PullRequest) { pullRequest.RequestedUsers = []string{"alice"} },
			func(pullRequest *PullRequest) { pullRequest.RequestedUsers = []string{"alice"} }, nil},
		{"request withdrawn", func(pullRequest *PullRequest) { pullRequest.RequestedUsers = []string{"alice"} }, nil, nil},
		{"auto-merge enabled", nil, func(pullRequest *PullRequest) { pullRequest.AutoMerge = true }, []string{EventAutoMergeEnabled}},
		{"auto-merge disabled", func(pullRequest *PullRequest) { pullRequest.AutoMerge = true }, nil, []string{EventAutoMergeDisabled}},
		{"several at once", nil, func(pullRequest *PullRequest) {
			pullRequest.ReviewDecision = ReviewDecisionApproved
			pullRequest.AutoMerge = true
		},
			[]string{EventApproved, EventAutoMergeEnabled}},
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

	if events[0].RowKey != current.Key() || !strings.HasPrefix(events[0].Summary, current.PullRequest.label()+": ") || events[0].Board != BoardName {
		t.Fatalf("event = %+v", events[0])
	}
}

func TestReviewRequestedSummaryNamesWhoWasAsked(t *testing.T) {
	previous := Row{PullRequest: eventPullRequest(nil)}
	current := Row{PullRequest: eventPullRequest(func(pullRequest *PullRequest) { pullRequest.RequestedUsers = []string{"alice"} })}

	events := pullRequestChanges(previous, current)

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

func withActivity(entries ...Activity) func(*PullRequest) {
	return func(pullRequest *PullRequest) { pullRequest.RecentActivity = entries }
}

func TestPullRequestChangesReportsNewCommentsAndReviewsByWhoWroteThem(t *testing.T) {
	writtenAt := time.Date(2026, 11, 10, 9, 0, 0, 0, time.UTC)
	tests := []struct {
		name     string
		activity Activity
		kind     string
		summary  string
	}{
		{"comment", Activity{Author: "alice", Time: writtenAt}, EventCommented, "alice commented"},
		{"approval", Activity{Author: "bob", Review: ReviewStateApproved, Time: writtenAt}, EventReviewed, "bob approved"},
		{"requested changes", Activity{Author: "bob", Review: ReviewStateChangesRequested, Time: writtenAt}, EventReviewed, "bob requested changes"},
		{"review comment", Activity{Author: "bob", Review: ReviewStateCommented, Time: writtenAt}, EventReviewed, "bob reviewed"},
	}
	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			previous := Row{PullRequest: eventPullRequest(nil)}
			current := Row{PullRequest: eventPullRequest(withActivity(test.activity))}

			events := pullRequestChanges(previous, current)

			if len(events) != 1 || events[0].Kind != test.kind || !strings.HasSuffix(events[0].Summary, ": "+test.summary) {
				t.Fatalf("events = %+v", events)
			}
		})
	}
}

func TestPullRequestChangesDoesNotReportActivityTheRowAlreadyHad(t *testing.T) {
	writtenAt := time.Date(2026, 11, 10, 9, 0, 0, 0, time.UTC)
	earlier := Activity{Author: "alice", Time: writtenAt}
	previous := Row{PullRequest: eventPullRequest(withActivity(earlier))}
	current := Row{PullRequest: eventPullRequest(withActivity(earlier, Activity{Author: "bob", Time: writtenAt.Add(time.Minute)}))}

	events := pullRequestChanges(previous, current)

	if len(events) != 1 || !strings.HasSuffix(events[0].Summary, ": bob commented") {
		t.Fatalf("events = %+v", events)
	}
}

func TestPullRequestChangesDoesNotReportABotsComment(t *testing.T) {
	previous := Row{PullRequest: eventPullRequest(nil)}
	current := Row{PullRequest: eventPullRequest(withActivity(Activity{Author: "renovate", IsBot: true, Time: time.Now()}))}

	if events := pullRequestChanges(previous, current); len(events) != 0 {
		t.Fatalf("events = %+v", events)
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
