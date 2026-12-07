---
title: Event feeds
status: draft
tags: [host, events, pull-requests]
created: 2026-12-07
updated: 2026-12-07
next_step: Get the user's approval, then dispatch the implementer for step 1.
---
# Event feeds

## Goal

A plugin can publish events from any source, and consume them, without knowing about board rows.
Things that happen (a comment, a review, marking ready) come from the source's own record with an id
and an author. Comparing rows is left for real changes in state.

## Approach

The host offers three ways to publish, each for one kind of source:

| Way | Use it for | Host does |
| --- | --- | --- |
| `host.Publish(events...)` | Something the plugin itself knows happened now, such as a session's reply | Delivers at once |
| `Board.Changes` / `Column.Changes` | A change in state between two loads: CI, conflicts, review decision, pull requests opening or leaving | Compares rows, sets the first load as the baseline (unchanged) |
| `host.AddFeed(plugin.Feed)` **(new)** | A source that lists what happened, with ids, which has to be polled | Polls in the background, sets the first poll as the baseline, delivers each id once |

**Event** gains two fields:

```go
// ID identifies the event at its source, such as a comment's id. Events with the same ID are
// delivered once. Empty means the event is never treated as a repeat.
ID string
// Actor is who did it, or "" for a change in state that nobody in particular made.
Actor string
```

**Feed** contribution (internal/plugin):

```go
// Feed is a source of events that has to be polled.
type Feed struct {
	Name string
	// Poll runs on a background goroutine and returns what the source lists now, newest or oldest
	// first. Events seen in an earlier poll are dropped by ID, and the first poll only sets what has
	// been seen.
	Poll func() ([]Event, error)
	// Interval is how often to poll; zero means the top-level refresh_interval.
	Interval time.Duration
}

func (host *Host) AddFeed(feed Feed)
// PollFeed polls the named feed now, as after an action that will show up in it. nil for an unknown name.
func (host *Host) PollFeed(name string) tea.Cmd
```

The host keeps the seen ids for each feed in memory, limited to the most recent few thousand. A failed
poll is skipped and tried at the next interval. It is not reported as an event, because the board
already shows failures to load.

**Consuming** does not change: `host.Subscribe`. Subscribers get `Actor` and `ID` for free. The events
store saves `actor` in a new column and ignores a second insert with the same non-empty ID.

**Pull requests** become the first real feed. The provider gets one method:

```go
// Timeline is what happened recently on the repository's open pull requests, the last few items of each.
Timeline(repository Repository) ([]TimelineItem, error)

type TimelineItem struct {
	ID          string
	PullRequest string // URL, which matches the row
	Kind        TimelineKind // comment, review, ready for review, converted to draft, review requested, auto-merge enabled or disabled
	Actor       string
	ActorIsBot  bool
	Review      ReviewState // for a review
	Subject     string      // the reviewer requested, when there is one
	Time        time.Time
}
```

The GitHub provider fills it with one GraphQL query for each repository, using
`timelineItems(last: 10, itemTypes: [ISSUE_COMMENT, PULL_REQUEST_REVIEW, READY_FOR_REVIEW_EVENT,
CONVERT_TO_DRAFT_EVENT, REVIEW_REQUESTED_EVENT, AUTO_MERGE_ENABLED_EVENT, AUTO_MERGE_DISABLED_EVENT])`.
This was checked against the real repositories, and each item has a stable id. The feed's `Poll` maps
items to events with the same kinds as today. Items by bots are left out, and the row is attached from
the board when it has one. `RecentActivity` and its comparison are removed, and so are the comparisons
for ready, draft, review requested, and auto-merge, because the feed now reports those with who did
them. `pullRequestChanges` keeps opened, left, review decision, conflicts, and pushes.

After posting a comment, submitting a review, or any other action whose result shows in the timeline,
the plugin returns `host.PollFeed` so the event appears at once. That replaces the row refresh added for
comments. That row refresh still updates the row itself, so it stays.

**Docs:** CLAUDE.md's contribution table gains Feed, and its Event row explains the three ways to
publish. The plugin guide (docs/writing-a-plugin.md) gets a short section only if the tickets example
can show a feed honestly; otherwise CLAUDE.md is enough.

## Steps

1. **Branch `event-feeds` from main.** Add `Event.ID` and `Actor`, the Feed contribution, and `PollFeed`,
   with host tests: the first poll is the baseline, a repeated id is delivered once, `PollFeed` polls
   now, and a failed poll does not stop later ones. Add the actor column to the store with a migration,
   and skip duplicate ids. Add the pull request timeline feed with provider tests on a canned response,
   and remove the row comparisons it replaces. Update CLAUDE.md and the README Events section.
   Verify with vet, gofmt, the tests, and a `--once` run. Then post a comment from prs on a test pull
   request and see the event once, with its author. The user does that step.

One branch, because the host feature needs its first real use in the same change.

## Risks

- **Query cost:** one more GraphQL query for each repository at every interval, the same size as the
  CI states query.
- **Restarts:** what happened while prs was closed is not reported, because the first poll is only a
  baseline. That is the same as today. Loading the seen ids from the events store would fix it later.
- **Timeline depth:** with `last: 10`, a burst of more than ten items on one pull request between polls
  loses the oldest of them.
- **Watcher:** the kinds stay the same, so it keeps working. Events will now carry an actor, and that
  could later let the watcher skip your own events if wanted.

## Notes and decisions
