---
title: Bug and performance pass
status: closed
tags: [host, pull-requests, watcher, workflows, agent-plans]
branch: main
created: 2026-12-12
updated: 2026-12-12
---
# Bug and performance pass

## Context

Four read-only reviews (host, pull request board, workflows/events/watcher, agent plans/sessions)
on main at 3cd9d9c, then fixes on one branch per area. Plan: plan/2026-12-12-bug-and-performance-pass.
The user also asked for feed events from while prs was closed; that became a fifth branch.

## Done

- #54 host: a row reload during a load becomes a fresh load; column fetches carry a sequence so an
  older fetch can't overwrite a newer one; the filter menu fits the terminal and scrolls;
  `plugins = []` is an error; a load keeps "Working…" and the editor notice.
- #55 watcher and workflows: shutdown waits (up to 5s) for the turn so `claude` isn't orphaned; run
  screen drops older loads; one shared 5-second recent-runs listing per repository; named-workflow
  listings four at a time; the chat ticks only while the watcher has work.
- #56 agent plans and sessions: a board shows rows a Load returned with an error, plus a "Refresh
  failed" notice (also in --once); checkouts load concurrently and cache `apl types`; notes wrap
  once per width; a transcript with no whole line in its tail isn't cached as empty; the Claude
  sessions listing is reused for 5 seconds (Send lists fresh).
- #57 feed catch-up: per-configuration `feeds-<hash>.json` in the state directory; the first poll
  after a restart delivers unseen events up to 24 hours back; the watcher prompt dates older events.
- #58 pull request board: drawn diff lines cached per file, width and side (600 ms to under 1 ms
  per frame on long lines); comments and reviews carry the commit they were written against;
  comment results reach the board after the screen closes; load ordering; forks aren't stack
  parents; paginated changed files; paths from the ---/+++ lines.

## In progress

Nothing. Not released yet; tagging is the user's call.

## Next steps

- Left out on purpose: host-wide caching of rendered cells (about 1.5 ms per key press at 1,000
  rows).
- Unconfirmed items from the reviews, worth checking if they show up:
  - Quoted non-ASCII paths in `gh pr diff`.
  - One unreadable repository failing the whole pull request board's GraphQL query. The host now
    supports rows with an error, so the GitHub provider could return the readable repositories.
  - `claude -p` error text lost on a non-zero exit.
  - `action_required` runs counted as failures.
  - The OSC 52 clipboard fallback writing to stdout during a frame.
- Board state changes (CI, merges) are not caught up across restarts; doing so needs plugins to
  save and restore rows.

## Gotchas

- `Host.Model()` never touches feed state; only `InteractiveModel()` does. Tests in internal/plugin
  must call `useStateDirectory(t)` to opt in. TestMain makes the state directory an error otherwise.
- A Load that returns rows with an error now shows those rows. Return `nil, err` when the rows
  shouldn't be shown.
- The diff's head commit is read at the same time as `gh pr diff`, not around it. A push in that
  sub-second window can still pair a diff with a newer commit. Fetching through the compare
  endpoint was declined.
- A review whose drafts span two commits is sent with the newest draft's commit.
