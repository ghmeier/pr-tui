package pullrequests

import (
	"testing"
	"time"
)

func TestDiffCacheDropsTheDiffsOfPullRequestsThatAreNoLongerOnTheBoard(t *testing.T) {
	provider := newFakeProvider()
	staying, leaving := provider.pullRequest(1), provider.pullRequest(3)
	cache := newDiffCache()
	cache.store(staying, loadedDiff{files: parseDiff(fixtureDiff)})
	cache.store(leaving, loadedDiff{files: parseDiff(fixtureDiff)})

	cache.retainOnly([]PullRequest{staying})

	if _, found := cache.lookup(staying); !found {
		t.Fatal("the diff of a pull request that is still on the board was dropped")
	}
	if _, found := cache.lookup(leaving); found {
		t.Fatal("the diff of a pull request that left the board was kept")
	}
}

func TestBoardLoadDropsTheDiffOfAPullRequestThatWasMerged(t *testing.T) {
	provider := newFakeProvider()
	merged := provider.pullRequest(3)
	board := &pullRequestBoard{provider: provider, diffs: newDiffCache(), members: newTeamMemberCache(func() time.Time { return time.Time{} })}
	board.diffs.store(merged, loadedDiff{files: parseDiff(fixtureDiff)})
	provider.close(merged, true)

	if _, err := board.load(); err != nil {
		t.Fatal(err)
	}

	if _, found := board.diffs.lookup(merged); found {
		t.Fatal("the diff of a pull request that left the board was kept")
	}
}
