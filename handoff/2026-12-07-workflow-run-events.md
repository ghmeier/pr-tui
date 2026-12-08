---
title: Workflow run events and the watcher's ignored events
status: open
tags: [workflows, events, watcher]
created: 2026-12-08
updated: 2026-12-08
---
# Workflow run events and the watcher's ignored events

Continues [the plan](../plan/2026-12-07-workflow-run-events.md). On local main (293bf2b..9d33292). Not pushed.

## What was built

- **Workflow run events** (plugins/workflows/events.go): `run_started`, `run_succeeded`, `run_failed`, `run_cancelled`, with `Actor` (who started the run) and `Detail` (the run URL). Runs sections report through `Board.Changes`; workflows sections through `Column.Changes` on the Last run column. Both call `runChanges`. Runs started from prs are not published; the next load reports them.
- **Watcher wake rule** (plugins/watcher/loop.go, settings.go): it wakes on every event except its own (board `watcher`) and those `[watcher] ignored_events` lists. Entries are `{ board, kind }`, either optional. The default ignores pull_requests opened, left, and closed, which was the old hardcoded rule. The tier check in `inScope` still applies to pull request events.

## Gotchas

- With no `ignored_events` in a configuration, the watcher now wakes for every workflow run event, including every CI run starting and finishing. In a configuration with a busy CI section that uses up `max_turns_per_hour` quickly. Ignore `{ board = "workflows:CI", kind = "run_started" }` or the whole board.
- Workflow events are not checked against pull request tiers, so CI runs of other people's pull requests wake the watcher unless ignored.
- A workflows section has no `Busy`, so its runs are noticed at `refresh_interval`.
- A runs section with a `status` filter does not report an outcome it hides, because the row leaves the board.
- Board names for `ignored_events` are `workflows:<section title>`, matched exactly.

## Next steps

- Add `ignored_events` to the personal configuration before running the new build with the watcher on.
- Push main and tag a release.
- Remove the worktrees with `wt remove`: workflow-run-events, watcher-ignored-events.
