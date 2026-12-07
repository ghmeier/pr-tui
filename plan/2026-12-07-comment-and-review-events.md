---
title: Comment and review events
status: completed
tags: [plugins, events, pull-requests]
created: 2026-12-07
updated: 2026-12-07
next_step: Push main and tag a release when ready.
---
# Comment and review events

## Goal

The Events board (and the watcher) hears about comments and submitted reviews on pull requests,
whoever wrote them and wherever they were written: from prs, on github.com, or by a session using
`gh`. Today the pull request board only reports what changes on its row (review decision, draft,
conflicts, auto-merge, reviewers, CI), and a comment changes none of those, so it is never reported.

## Approach

Detect activity the same way every other pull request event is detected: put it on the row, and
let `pullRequestChanges` compare the row before and after a load or a row refresh.

**Neutral types** (`plugins/pullrequests/types.go`):

```go
// Activity is a comment on the pull request's conversation, or a submitted review.
type Activity struct {
	Author string
	IsBot  bool
	// Review is the state of a submitted review, or ReviewStateNone for a conversation comment.
	Review ReviewState
	// Time is when the comment was written or the review was submitted.
	Time time.Time
}

// on PullRequest:
	// RecentActivity is the latest conversation comments and submitted reviews, oldest first.
	RecentActivity []Activity
```

**GitHub provider** (`plugins/pullrequests/github/queries.go`, `pullRequestNodeFields`): add
`comments(last: 5) { nodes { author { login __typename } createdAt } }` and
`reviews(last: 5, states: [APPROVED, CHANGES_REQUESTED, COMMENTED]) { nodes { author { login __typename } state submittedAt } }`,
merged and sorted by time into `RecentActivity`. Bodies are left out to keep the bulk query small;
agents read them with `pull_request_conversation`. Pending reviews are excluded by the states filter.
Checked against real data: a line comment or a reply submitted on its own shows up as a COMMENTED
review, so these two connections cover the conversation and the diff. A review's `createdAt` is
when it was started, so `submittedAt` is the time to use.

**Events** (`plugins/pullrequests/events.go`): two new kinds.

- `EventCommented = "commented"`: "storefront #12: alice commented"
- `EventReviewed = "reviewed"`: "storefront #12: alice approved" / "requested changes" / "reviewed"

An activity is new when its time is after the newest activity on the previous row. Bot authors
are not reported (CI bots post on every push). `EventReviewed` overlaps `EventApproved` and
`EventChangesRequested` on purpose: those report the pull request's decision changing, these
report one person's review.

**Immediate report for comments posted from prs:** after `commentPostedMessage` succeeds, the diff
and description screens also run `plugin.Effect{RefreshRow: selection.Row}`, as `submitReview`
already does, so the event shows without waiting for the next refresh.

No configuration change. No host change.

## Steps

1. **Done (f27235d..1403498, fast-forwarded onto local main).** Branch `comment-events` from main. Types, GitHub query and parsing, the two event kinds,
   the row refresh after posting, README Events section and watcher section updated. Tests: provider
   test for parsing activity from a canned response (bots flagged, reviews use submittedAt, sorted);
   `pullRequestChanges` reports a new comment and a new review with the author, does not report
   activity already on the previous row, and does not report a bot. Verified with `go vet`, `gofmt`,
   `go test ./...`, and a `--once` run.
2. **Done (ef4e83e..1992881, fast-forwarded onto local main).** Branch `watcher-quiet-period` from main, in parallel with step 1 (only the watcher package
   and the watcher section of the README). The watcher waits for 30 seconds without a new event
   before a turn, restarting the wait on each event, and starts at most 2 minutes after the first
   queued event. Messages from the person still start a turn at once.

## Risks

- Query cost: two more small connections on up to 100 pull requests per repository. No bodies, so
  the payload grows by a few hundred bytes per pull request.
- More than five comments between two refreshes: only the five latest are reported. Acceptable.
- The watcher wakes on every pull request event except opening and leaving, so it will wake on
  comments too. See the decision below.

## Notes and decisions

- 2026-12-07: Approved. The watcher wakes on every comment and review, the viewer's own included; no
  filter by author. Also add `EventPushed = "pushed"` ("new commits pushed") when `HeadCommit`
  changes between two rows, in the same step.
- 2026-12-07: The user asked to throttle with a quiet period: collect events until 30 seconds pass
  with none, then send them together. Applied to the watcher's turns, not the Events board, which
  stays a live log. Added a 2-minute ceiling so a steady stream of events cannot postpone a turn forever.
- 2026-12-07: Posting a comment now refreshes the row. The host used to clear the board's notice when any
  row reload finished, which wiped "Comment posted" (and "Description updated", already on main). A reload
  started by an effect without a Command now keeps the notice. A whole-board load still clears it.
- 2026-12-07: Separate bug report: sessions started by start_session had only the system PATH, because
  `kitty @ launch` runs the command with kitty's own environment. Fixed in configuration: README, the starter
  file, and the user's config wrap the command in `/bin/zsh -lic 'exec "$@"' zsh` (commit 09b8f51).
- Left alone: a push by a bot is still reported as pushed; only the five latest comments and reviews are read
  per refresh; the watcher's 2-minute ceiling counts from when settling starts, not the first event's time.
