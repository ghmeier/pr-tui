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

// ciObservation shows the watcher the same state for each of the pull requests, as one load would.
func ciObservation(watcher *ciWatcher, pullRequests []PullRequest, state CIState) {
	known := map[string]PullRequest{}
	states := map[string]any{}
	for _, pr := range pullRequests {
		known[pr.URL] = pr
		states[pr.URL] = state
	}
	watcher.observe(known, states)
}

func TestCIWatcherReportsOnlyChangesAfterTheFirstStateSeen(t *testing.T) {
	var published []plugin.Event
	watcher := newCIWatcher(func(events ...plugin.Event) { published = append(published, events...) })
	pr := eventPullRequest(nil)

	ciObservation(watcher, []PullRequest{pr}, CIStateRunning)
	ciObservation(watcher, []PullRequest{pr}, CIStateRunning)
	if len(published) != 0 {
		t.Fatalf("published before any change: %v", published)
	}
	ciObservation(watcher, []PullRequest{pr}, CIStateFailing)
	ciObservation(watcher, []PullRequest{pr}, CIStateFailing)
	ciObservation(watcher, []PullRequest{pr}, CIStatePassing)

	if kinds := eventKinds(published); !slices.Equal(kinds, []string{EventCIFailed, EventCIPassed}) {
		t.Fatalf("kinds = %v", kinds)
	}
	if published[0].RowKey != pr.URL || published[0].Summary != pr.label()+": CI failed" {
		t.Fatalf("event = %+v", published[0])
	}
}

func TestCIWatcherIgnoresPullRequestsThatTheLoadWasNotFor(t *testing.T) {
	var published []plugin.Event
	watcher := newCIWatcher(func(events ...plugin.Event) { published = append(published, events...) })
	pr := eventPullRequest(nil)
	other := eventPullRequest(func(other *PullRequest) { other.URL += "-other" })
	ciObservation(watcher, []PullRequest{pr}, CIStatePassing)

	watcher.observe(map[string]PullRequest{other.URL: other}, map[string]any{pr.URL: CIStateFailing})

	if len(published) != 0 {
		t.Fatalf("published = %v", published)
	}
}
