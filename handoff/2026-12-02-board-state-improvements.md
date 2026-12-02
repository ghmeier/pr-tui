---
title: Base column, conflict mark, ready-on-merge, and header marks
status: open
tags: [pullrequests]
created: 2026-12-02
updated: 2026-12-02
---
# Base column, conflict mark, ready-on-merge, and header marks

Plan: [plan/2026-12-02-board-state-improvements](../plan/2026-12-02-board-state-improvements.md)

## What was built

- #27 `base-branch-and-conflicts`: `PullRequest.BaseBranch` and `PullRequest.HasConflicts`, read from `baseRefName` and `mergeable` in the GitHub provider's `pullRequestNodeFields`. A "Base" column after "Branch", and 💥 in State between ⏩ and the CI mark.
- #25 `merge-marks-draft-ready`: merge now and enabling auto-merge mark a draft ready first through `afterMarkingReady` in `plugins/pullrequests/actions.go`, which review requests use too.
- #26 `state-marks-in-screen-headers`: host method `Selection.Cell(columnHeader)` draws a cell, including columns drawn within it, through the same `joinedCell` helper the table uses. `headerLabel` in `plugins/pullrequests/columns.go` puts the State marks between the label and the title on the diff and description screens.

## Gotchas

- `mergeable` is UNKNOWN until GitHub computes it, so 💥 can appear only after a refresh.
- `Selection.Cell` calls `Column.Cell`, so it belongs on the update loop (a screen's View), not in an `Effect.Command`.
- Test fixture pull request 1 is a draft; merge tests on it now expect a `SetDraft` call first.

## Next steps

- Review and merge #25, #26, #27. They merge cleanly in any order.
