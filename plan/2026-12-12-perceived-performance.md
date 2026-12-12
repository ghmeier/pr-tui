---
title: Faster start, cheaper refreshes
status: draft
next_step: Waiting for the user's approval to start steps 1 and 2.
tags: [performance, host, pull-requests, workflows]
created: 2026-12-12
updated: 2026-12-12
---
# Faster start, cheaper refreshes

## Goal

prs shows rows within a fraction of a second of starting, opens a pull request's diff without
waiting, and spends far less of the shared GitHub rate limit, so agents on the same login don't
stall.

Measured on the user's configuration at 761917b (7 repositories, about 40 open pull requests,
692 plans, 5 workflow sections): boards show rows 2.6–3.9 s after start, and the Last run column
fills at 5.5 s. GraphQL use is about 3,300 of 5,000 points per hour, three quarters of it the
timeline feed. The update loop costs at most 2.3 ms per frame, so drawing is left alone.
Research: research/2026-12-12-push-events-and-conditional-requests. `gh event` is out by the
user's decision.

## Steps

### 1. `cheaper-github-calls`: providers only, no host change

- Timeline feed (`plugins/pullrequests/github/timeline.go`): ask for as many pull requests as the
  repository has open, plus a margin (from the board's last load), not 100. GraphQL use drops to
  about 1,000 points per hour.
- `Workflows()` (`plugins/workflows/github/workflows.go`) holds a lock per repository while it
  fetches, as `recentRuns` does: 8 calls at start instead of 32.
- Last run column (`plugins/workflows/workflowsboard.go` `lastRunsOf`): deliver the workflows the
  shared run listing answers in one fetch and the fallbacks in another; fallbacks 8 at a time.
  The column fills at about 2 s instead of 5.5 s.
- Run listings send `If-None-Match` with the last ETag; an unchanged answer (304, free) reuses the
  kept body. Page size 50 instead of 100 (the 100 page is 1.4 MB and takes 2–4 s).
- The Plan column on the pull request board reuses the plans board's recent `apl ls` per checkout;
  a failed team-members lookup is remembered for an hour instead of retried every load.
- Move `reviewDecision` out of the board query into a column fetch, as line counts and CI already
  are, if nothing on the board sorts or filters on it at load time.

### 2. `refresh-indicator`: host

- The status line says a board is refreshing whenever a load is in flight, not only after `r`.

### 3. `saved-rows-at-start`: host and the boards that opt in

- A board may offer `Snapshot` (encode its rows and column values, decode them) in
  `internal/plugin`. After each successful load the host saves it in the background to the state
  directory, one file per configuration, as feeds do. At start the host shows the saved rows at
  once with "saved HH:MM · refreshing…", then replaces them when the first load lands.
- Saved rows never set the baseline, so the first real load reports no change events.
- Pull requests, workflows, and agent plans opt in. Events already loads from SQLite.
- Actions work on saved rows at once; whatever is no longer valid fails at GitHub with its usual
  notice.

## Left out

- Prefetching a diff when the cursor rests on a row: the user chose to keep diffs loading on
  open.
- Loading pull requests repository by repository as each answers: about 1 s sooner on start, but
  needs streaming loads in the host; reconsider after step 3.
- Optimistic updates after actions: they already reload the row.
- Update-loop drawing: under 2.3 ms per frame at real sizes.

## Risks

- Saved rows from days ago look current: the status line must say they are saved until the first
  load lands.
- Sizing the timeline query from the last load could miss a pull request opened since; the margin
  and the next poll cover it.
