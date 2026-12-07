---
title: Event feeds
status: open
tags: [host, events, pull-requests]
created: 2026-12-07
updated: 2026-12-07
---
# Event feeds

Continues [the plan](../plan/2026-12-07-event-feeds.md), which replaces the earlier [comment events work](../plan/2026-12-07-comment-and-review-events.md). On local main (5265cb8..293bf2b). Not pushed.

## What was built

- **Three ways to publish** (CLAUDE.md lists them): `Board.Changes` for state between loads; `host.AddFeed(plugin.Feed)` for a polled source with ids; `host.Publish` for what a plugin knows now. Consumers still use `host.Subscribe`.
- **Feed** (internal/plugin/feeds.go): the host polls on a timer (zero Interval means refresh_interval), takes the first successful poll as the baseline, delivers each `Event.ID` once, runs one poll per feed at a time (`PollFeed` during a poll queues one more), and drops events dated more than 5 minutes before the first poll. `--once` does not poll.
- **Event.ID and Event.Actor.** The host attaches the board's row when an event has Board and RowKey but no Row.
- **Effect.After:** a command started after `Command` succeeds, used to return `host.PollFeed` after an action.
- **Events store:** `actor` and `source_id` columns, added to old databases after checking `pragma_table_info`; unique on (board, source_id) with INSERT OR IGNORE.
- **Pull request timeline feed** (plugins/pullrequests/feed.go, github/timeline.go): comments, reviews, ready, draft, review requests, auto-merge, with the actor; bots dropped. Row comparisons now cover only opened, left, review decision, conflicts, and pushes.

## Gotchas

- `plugintest.Start` calls `RefreshAll`, not `Init`, so feeds do not poll in plugin tests until `host.PollFeed` is run.
- A feed event with no ID is delivered on every poll after the first.
- A model with feeds but no boards panics in `RefreshAll`. That was true of any model without boards before this change too.

## Next steps

- Post a comment from prs and check that the Events board shows it once, with the author.
- Push main and tag a release.
- Remove the merged worktrees with `wt remove`: event-feeds, watcher-quiet-restart, comment-events, watcher-quiet-period.
- Later: load the seen ids from the events store, so events that happen while prs is closed are reported.
