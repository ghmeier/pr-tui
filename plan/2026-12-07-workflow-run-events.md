---
title: Workflow run events
status: completed
next_step: Done; see the handoff
tags: [workflows, events]
created: 2026-12-08
updated: 2026-12-08
---
# Workflow run events

## Goal

The Workflows tab reports when a run starts and how it ends, so the Events board (and `search_events`) shows deploys, CI runs, scheduled jobs, and runs started from prs (the `x` form or the `start_workflow` tool), with who started each.

## Approach

No host changes. The workflows plugin uses the two existing ways to report changes in state:

- **Runs sections** (`kind = "runs"`, such as Deploys and CI): `Board.Changes` on `RunRow`, keyed by run URL.
- **Workflows sections** (`kind = "workflows"`, such as Run command and Scheduled): `Column.Changes` on the Last run column, comparing the `lastRun` values.

Both call one function that compares a run before and after:

| Before | After | Event |
| --- | --- | --- |
| none, or a different run | queued or running | `run_started` |
| none, or a different run | finished | its outcome only |
| the same run, unfinished | finished | `run_succeeded`, `run_failed`, or `run_cancelled` |
| the same run, finished | queued or running (a re-run) | `run_started` |
| anything | gone, skipped, or never run | nothing |

Exported kinds in `plugins/workflows/events.go`: `EventRunStarted`, `EventRunSucceeded`, `EventRunFailed`, `EventRunCancelled`. Each event has the board's name, the row key, `Actor = run.Actor`, `Detail = run.URL`, and a summary like `storefront Deploy CI: failed (Ship the cart)`; a started run adds its branch.

A run started from prs is reported by the next load that lists it, not by `host.Publish`, so it is reported once and runs started on GitHub are reported the same way. The actor is the login of whoever started it.

No new settings in `[workflows]`. Each tab stays independent of the others: which events matter to the watcher is decided in the watcher.

**Watcher.** The watcher wakes on any event except its own and those that `[watcher] ignored_events` lists:

```toml
[watcher]
# Events that do not wake the watcher. Each entry names a board, a kind, or both; an entry
# without a board matches every board. Leaving the key out ignores a pull request opening,
# leaving the board, and closing without a merge.
ignored_events = [
  { board = "pull_requests", kind = "opened" },
  { board = "pull_requests", kind = "left" },
  { board = "pull_requests", kind = "closed" },
  { board = "workflows:CI", kind = "run_started" },
]
```

Setting the key replaces the default. The tier check for pull request events is unchanged.

## Steps

Both branches start from main and run in parallel; they touch different packages and different README sections. The second is rebased on the first before main is fast-forwarded (verify locally, no pull requests).

1. ✅ **workflow-run-events** (f18ef4a, dd5391a on main) (from main): the comparison, both wirings, README lines under Events and the workflows section. Tests drive the real host with the fake provider: a runs board reports nothing on its first load, `run_started` for a new running run, `run_failed` when a running run finishes failed; a workflows board reports `run_started` when the last run becomes a new run and the outcome when it finishes. Verify with `go vet`, `gofmt`, `go test ./...`, and a `--once` run.
2. ✅ **watcher-ignored-events** (6a2c076, 955a0f2, 9d33292 on main) (from main): the setting with its default and validation, the wake rule, README and starter file. Tests: settings accept and reject forms; a workflow event wakes the watcher by default; an event matching an entry does not; the watcher's own events never do.

## Risks

- A workflows section has no `Busy`, so it refreshes at `refresh_interval`; a Run Command finishing is reported up to that long after.
- A run listed by two sections is reported once per section.
- The CI section reports one start and one end per pushed commit, which is a lot of rows on the Events board.

## Notes and decisions

- 2026-12-07: User chose to report starts for every run, CI included, and to filter in the watcher rather than in the workflows plugin, so each tab's configuration stays independent. The watcher wakes on any event by default, configurable. Land by fast-forwarding main after local verification.
- 2026-12-07: Both landed on local main by fast-forward (293bf2b..9d33292), not pushed. newTurnLoop takes the ignore list. A runs section with a status filter that hides an outcome does not report it, because the row leaves the board. A finished run whose status changes again (failed to cancelled) reports nothing. A session's reply can now be ignored, so the README says only the person's own messages always wake the watcher.
