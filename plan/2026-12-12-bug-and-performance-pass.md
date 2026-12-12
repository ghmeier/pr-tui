---
title: Bug and performance pass
status: completed
next_step: Four implementers run in parallel, one per branch below; then a refactor pass on each, verification, and pull requests.
tags: [host, pull-requests, watcher, workflows, agent-plans]
created: 2026-12-12
updated: 2026-12-12
---
# Bug and performance pass

## Goal

Fix the verified bugs and the performance problems that four read-only reviews (one per area)
found on main at 3cd9d9c, so that long diff lines don't stall the interface, actions and comments
don't get undone or lost, quitting stops the watcher's agent, and refreshes start fewer
subprocesses.

## Approach

One branch per area. The areas touch different packages, so the branches run in parallel. No
configuration changes and no new contribution types.

## Steps

### 1. `fix-pull-request-board`: the pull request board and its GitHub provider

- Diff rendering: cache each diff line's wrapped, highlighted parts per width (cleared when
  `rowsKey` changes) so a frame indexes into them instead of rendering a line once per wrapped
  part. Applies to the unified and the split view.
- Line comments post against the head commit of the diff on screen: `Diff` also returns the
  commit it diffed, the screen keeps it, and `PostComment` uses it instead of `pr.HeadCommit`.
- A comment's result reaches the board when its screen has closed, the way `updateDescription`
  already does through `selection.Run`; a failure notice keeps the text.
- The diff screen ignores `commentPostedMessage` for conversation targets.
- Comment and conversation loads carry a counter; older results are dropped.
- Stack detection leaves cross-repository pull requests out (fetch `isCrossRepository`).
- The changed-files listing for `v` is paginated.
- A file's path comes from the `+++ b/` line (or `--- a/` when the file was deleted), not the
  `diff --git` header.

### 2. `fix-host-load-ordering`: the host

- A row reload while a full load is running also sets `reloadAgain`, so the full load is followed
  by a fresh one.
- Column fetches are stamped with a counter that increases on each fetch start, and an older
  fetch never overwrites a newer one.
- The filter menu is limited to the height available and scrolls around its cursor.
- No enabled board is a plain-language error for the interactive program.
- A load keeps the notice while an action is running or the editor is open.

### 3. `fix-watcher-and-workflows`

- Watcher `shutdown` cancels the turn and waits for it to stop, with a bound of a few seconds.
- The run screen ignores loads older than the newest.
- The GitHub workflows provider shares the unfiltered run listing per repository for a few
  seconds; `Runs` calls for named workflows run at most four at a time.
- The chat ticks only while the watcher is working or messages are queued.

### 4. `fix-agent-plans-and-sessions`

- One failing checkout no longer empties the board: show the others and report the failure.
- Checkouts load concurrently; `apl types` is cached per checkout.
- The document screen's notes are wrapped once per width.
- A transcript whose tail has no line break is not cached as empty.
- The Claude sessions listing is reused for a few seconds, so the two Session columns and `Send`
  share one `claude agents` call.

### 5. `feed-catch-up`: events from while prs was closed (after step 2 lands)

- The host saves each feed's last successful poll start and its seen event IDs (bounded, as
  today) to `$XDG_STATE_HOME/prs/feeds.json` (or `~/.local/state/prs/feeds.json`), written after
  each poll that changes them, keyed by feed name.
- On start, a feed with a saved record is already baselined: its first poll delivers events whose
  ID was not seen and that are dated after the saved poll start, but no more than 24 hours back.
  A feed without a record, or with an unreadable one, baselines as today.
- Covers the pull request timeline feed (comments, reviews, pushes) and the workflow runs feed.
  Board state changes (CI, conflicts, merges) are not caught up.
- Tests use a temporary state path; no configuration setting.

## Risks

- The diff render cache must stay correct across width changes, the split toggle, and comment
  rows; the tests cover each.
- The commit returned with the diff must come from the same `gh` call as the diff, or the two can
  still disagree.
- Waiting on shutdown must stay bounded so quitting never hangs.

## Left out

- Host-wide caching of rendered cells: about 1.5 ms per key press at 1,000 rows, not worth it yet.
- Items the reviewers could not confirm: quoted non-ASCII paths, one unreadable repository failing
  the whole pull request board, `claude -p` error text lost on a non-zero exit,
  `action_required` runs counted as failures, the OSC 52 clipboard fallback.
