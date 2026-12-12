---
title: Faster start, cheaper refreshes
status: closed
tags: [performance, host, pull-requests, workflows]
branch: main
created: 2026-12-12
updated: 2026-12-12
---
# Faster start, cheaper refreshes

## Context

Plan: plan/2026-12-12-perceived-performance. Research: research/2026-12-12-push-events-and-conditional-requests
(`gh event` was ruled out by the user). Measured on the user's configuration at 761917b.

## Done

- #59: the status line says "refreshing…" whenever a load is in flight.
- #60: the timeline feed's page follows each repository's open count (about 3,300 to about 1,000
  GraphQL points per hour); workflow lists fetched once per repository; Last run delivered in two
  fetches, fallbacks 8 at a time; run listings use If-None-Match (a 304 reuses the kept body; gh
  reports it as an error ending in "HTTP 304", checked against the real gh); page size 50; one
  `apl ls` per checkout shared for 3 s; failed team-member lookups cached for an hour.
- #61: boards opt in with `Board.Restore` / `Column.Restore` and show the last session's rows at
  once ("saved HH:MM · refreshing…"), from `boards-<hash>.json` in the state directory.

## Next steps

- Not done on purpose: diff prefetch (user's choice), loading pull requests per repository as each
  answers, optimistic updates, update-loop drawing (2.3 ms per frame at most).
- Not released; tagging is the user's call.

## Gotchas

- Restored rows never set the baseline, give tools no rows, and are rebuilt from current settings.
  A plugin adding a saved row type must keep it JSON round-trippable (exported fields) and bump
  `savedBoardsFormat` when a saved type changes shape or meaning, including reordering iota enums.
- Round-trip tests must build times in UTC without a monotonic reading; CI runs in UTC.
- State writes wait `stateWriteDelay` (2 s); TestMain in internal/plugin sets it to 0.
