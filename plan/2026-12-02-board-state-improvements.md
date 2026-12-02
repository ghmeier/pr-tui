---
title: Base branch, conflict mark, ready-on-merge, and state marks in screen headers
status: completed
tags: [plugins, pullrequests]
created: 2026-12-02
updated: 2026-12-02
next_step: Done; the three pull requests (#25, #26, #27) await review and merge.
---
# Base branch, conflict mark, ready-on-merge, and state marks in screen headers

## Goal

On the pull request board a user can:

- See each pull request's base branch (the branch it merges into) in a "Base" column next to "Branch".
- See 💥 in the State column when a pull request has merge conflicts.
- Merge now or enable auto-merge on a draft without marking it ready first: the merge marks it ready.
- See the same State marks (review, waiting on you, queue, auto-merge, conflicts, CI, and marks other plugins add, such as agent sessions) in the header of the diff and description screens.

No configuration changes.

## Approach

### Base column and conflict mark (provider data)

- `PullRequest` gains `BaseBranch string` and `HasConflicts bool` (neutral, no GitHub vocabulary).
- The GitHub provider adds `baseRefName` and `mergeable` to `pullRequestNodeFields`, so both the full load and the single-row refresh get them. `HasConflicts` is `mergeable == "CONFLICTING"`; `UNKNOWN` (GitHub still computing) counts as no conflicts, and a later refresh picks it up.
- New column `{Header: "Base", MaxWidth: 20}` directly after "Branch".
- `stateMarks` adds 💥 after the auto-merge mark and before the CI mark.

### Merging marks a draft ready

- In `plugins/pullrequests/actions.go`, `mergeNow` and `setAutoMerge(selection, true)` call `provider.SetDraft(pr, false)` first when `pr.IsDraft`, and stop if that fails. Same pattern as `requestReview`. Disabling auto-merge never touches draft state.
- Notices say so for a draft, e.g. "Marking repo #1 ready and merging…" and "Marking repo #1 ready and enabling auto-merge…". The merge confirmation for a draft adds that it will be marked ready.
- Stays in the plugin, not the provider: the provider's `Merge` and `SetAutoMerge` keep doing one thing.

### State marks in the screen headers (host extension)

- Host: `Selection.Cell(columnHeader string) []ui.Segment` draws the row's cell for that column from the selection's copy of the loaded data, including the columns drawn within it (`Column.Within`), exactly as the table draws it. Returns nil for an unknown header. Runs on the update loop, like `Column.Cell`. `boardState.cells()` and `Selection.Cell` share one helper that joins the within-columns, so the two cannot drift.
- Diff and description screens draw `screen.selection.Latest().Cell(StateColumn)` in their header, between the label and the title (`repo #12  ✅ ⏩ 🟢  Title  +10 −2`), so the marks survive truncation of a long title and update as the board reloads.

## Steps

1. **Done, #27.** **`base-branch-and-conflicts`** from main: provider fields, query fields, Base column, 💥 mark. Tests: provider parses `baseRefName` and `mergeable` from a canned response (CONFLICTING and MERGEABLE); board shows the base branch; State shows 💥 for a conflicting pull request and not otherwise.
2. **Done, #25.** **`merge-marks-draft-ready`** from main: actions only. Tests drive the board with the fake provider: merging a draft calls SetDraft(false) then Merge; enabling auto-merge on a draft does the same with SetAutoMerge; a failed SetDraft skips the merge; a ready pull request is merged without SetDraft.
3. **Done, #26.** **`state-marks-in-screen-headers`** from main: `Selection.Cell` in `internal/plugin`, used by both screens. Tests: host test with a fake board where a within-column adds to a column, asserting `Selection.Cell` matches what the table draws; screen tests that the diff and description headers show the loaded CI mark.

The three touch different files (step 1: types, github queries, columns; step 2: actions; step 3: internal/plugin and the two screens), so they run in parallel. Shared test fixtures in `support_test.go` are the only likely overlap.

## Risks

- `mergeable` is computed lazily by GitHub and can read `UNKNOWN` on the first load. Accepted: the mark appears on a later refresh.
- Asking for `mergeable` on 100 pull requests per repository might slow the main query. Step 1 checks with a read-only `--once` run; if it is noticeably slower, move it into the CI states query, which already loads in the background.
- Header width: marks plus line counts take room from the title on narrow terminals. The title is what truncates.

## Notes and decisions

- 2026-12-02: The user asked for a "head" column; they meant the base branch. Header "Base".
- 2026-12-02: Conflict mark is 💥 (user's choice).
- 2026-12-02: Asking for `mergeable` showed no measurable slowdown in a read-only run, so it stays in the main query.
- 2026-12-02: Marking a draft ready first is now one helper, `afterMarkingReady` in actions.go, shared by merge now, auto-merge, and review requests.
- 2026-12-02: The three branches merge together cleanly; the combined tree passes all tests.
