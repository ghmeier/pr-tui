package github

import (
	"reflect"
	"testing"
	"time"

	"github.com/ghmeier/pr-tui/plugins/workflows"
)

const queuedPullRequests = `{"data": {"repository": {"mergeQueue": {"entries": {"nodes": [
  {"position": 1, "state": "MERGEABLE", "enqueuedAt": "2026-11-10T12:00:00Z", "estimatedTimeToMerge": 480,
   "pullRequest": {"number": 501, "title": "Cache the cart", "url": "https://github.com/acme/storefront/pull/501", "author": {"login": "first"}},
   "headCommit": {"statusCheckRollup": {"state": "SUCCESS"}}},
  {"position": 2, "state": "AWAITING_CHECKS", "enqueuedAt": "2026-11-10T12:05:00Z", "estimatedTimeToMerge": null,
   "pullRequest": {"number": 502, "title": "Resize the banner", "url": "https://github.com/acme/storefront/pull/502", "author": null},
   "headCommit": {"statusCheckRollup": {"state": "PENDING"}}},
  {"position": 3, "state": "LOCKED", "enqueuedAt": "2026-11-10T12:06:00Z", "estimatedTimeToMerge": null,
   "pullRequest": {"number": 503, "title": "Drop the old route", "url": "https://github.com/acme/storefront/pull/503", "author": {"login": "third"}},
   "headCommit": null}
]}}}}}`

func TestMergeQueueParsesEveryFieldTheBoardUses(t *testing.T) {
	stub := stubShell(t, queuedPullRequests)

	entries, err := newProvider(nil).MergeQueue(storefront)

	expected := []workflows.QueueEntry{
		{
			Repository: storefront, Position: 1, State: workflows.QueueStateMergeable, Checks: workflows.RunStatusSucceeded,
			Number: 501, Title: "Cache the cart", URL: "https://github.com/acme/storefront/pull/501", Author: "first",
			EnqueuedAt: time.Date(2026, 11, 10, 12, 0, 0, 0, time.UTC), EstimatedTimeToMerge: 8 * time.Minute,
		},
		{
			Repository: storefront, Position: 2, State: workflows.QueueStateAwaitingChecks, Checks: workflows.RunStatusRunning,
			Number: 502, Title: "Resize the banner", URL: "https://github.com/acme/storefront/pull/502", Author: "ghost",
			EnqueuedAt: time.Date(2026, 11, 10, 12, 5, 0, 0, time.UTC),
		},
		{
			Repository: storefront, Position: 3, State: workflows.QueueStateLocked, Checks: workflows.RunStatusQueued,
			Number: 503, Title: "Drop the old route", URL: "https://github.com/acme/storefront/pull/503", Author: "third",
			EnqueuedAt: time.Date(2026, 11, 10, 12, 6, 0, 0, time.UTC),
		},
	}
	if err != nil || !reflect.DeepEqual(entries, expected) {
		t.Fatalf("entries = %+v, expected %+v, error = %v", entries, expected, err)
	}
	stub.assertCommands(t, []string{"gh", "api", "graphql", "-f", "query=" + mergeQueueQuery, "-f", "owner=acme", "-f", "name=storefront"})
}

func TestMergeQueueOfARepositoryWithoutOneIsEmptyAndNotAnError(t *testing.T) {
	stubShell(t, `{"data": {"repository": {"mergeQueue": null}}}`)

	entries, err := newProvider(nil).MergeQueue(storefront)

	if err != nil || len(entries) != 0 {
		t.Fatalf("entries = %+v, error = %v", entries, err)
	}
}

func TestMergeQueueReturnsTheErrorOfGh(t *testing.T) {
	stubShellWith(t, func([]string) ([]byte, error) { return nil, errorFromGh })

	_, err := newProvider(nil).MergeQueue(storefront)

	if err != errorFromGh {
		t.Fatalf("error = %v", err)
	}
}

func TestMergeQueueStatesMapToTheNeutralStates(t *testing.T) {
	for text, expected := range map[string]workflows.QueueState{
		"QUEUED":          workflows.QueueStateQueued,
		"AWAITING_CHECKS": workflows.QueueStateAwaitingChecks,
		"MERGEABLE":       workflows.QueueStateMergeable,
		"UNMERGEABLE":     workflows.QueueStateUnmergeable,
		"LOCKED":          workflows.QueueStateLocked,
	} {
		if state := queueStateFrom(text); state != expected {
			t.Errorf("%s = %v, expected %v", text, state, expected)
		}
	}
}

func TestMergeQueueCheckStatesMapLikeThePullRequestCheckStates(t *testing.T) {
	for text, expected := range map[string]workflows.RunStatus{
		"SUCCESS":  workflows.RunStatusSucceeded,
		"FAILURE":  workflows.RunStatusFailed,
		"ERROR":    workflows.RunStatusFailed,
		"PENDING":  workflows.RunStatusRunning,
		"EXPECTED": workflows.RunStatusRunning,
	} {
		if status := checksStatusFrom(text); status != expected {
			t.Errorf("%s = %v, expected %v", text, status, expected)
		}
	}
}
