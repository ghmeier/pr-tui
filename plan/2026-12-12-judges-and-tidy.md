---
title: Comment and test judges for prs, and a tidy-up against them
status: active
tags: [judges, tests, comments]
created: 2026-12-12
updated: 2026-12-12
next_step: Get the user's approval, then dispatch step 1 in ~/git/claude-plugins.
---
# Comment and test judges for prs, and a tidy-up against them

## Goal

Every edit Claude makes in prs has its new comments judged, and every pull request has its
new tests judged, against the strict bundled rubrics of the `judges@pavilion-dev-tools`
plugin. The existing code is brought to the same standard, so new and old code match.

## Approach

The plugin lives in `~/git/claude-plugins` (`CoProcure/claude-plugins`). Today it is enabled
only in gazebo, and it cannot read Go:

- The comment judge reads only the extensions in `comment_extensions`, which default to
  Python and JavaScript. Go uses `//` and `/* */`, which the non-Python scanner already handles,
  so adding `go` to the default list is enough.
- The test judge hard-codes `*.py`, `*.ts`, `*.tsx`, `*.js`, `*.jsx`, treats only `tests/`,
  `test_*.py`, and `*.test|spec.[jt]sx?` as test files, and names tests by `def test_` or
  `it(`/`test(`. It needs `*.go`, `_test.go` files, and top-level `func TestXxx(` names.
- The bundled test rubric's Merge section names `parametrize` and `it.each`; it gains Go's
  table-driven test (a case in the sibling's table) so the judge can propose merges in Go.

prs uses the bundled rubrics unchanged (the user chose the strict ones), so it needs only
`.claude/settings.json`:

```json
{ "enabledPlugins": { "judges@pavilion-dev-tools": true } }
```

`CLAUDE.md` changes to match the rubrics: the Comments convention points to the bundled
comment rubric (no comments by default), and the Tests convention drops "Pair the positive
case with the negative one" and points to the bundled test rubric. The agent definitions in
`.claude/agents/` and skills that restate the old comment or test rules change the same way.

For the tidy-up, the test judge judges existing tests by hand without any plugin change: on
a scratch branch, commit the deletion of a package's `_test.go` files, then commit their
restoration, and run `judge-new-tests.sh <deletion commit> <restoration commit>`. Every test
then counts as added. Act only where both judges agree on DELETE or MERGE, as the hook does.
The diff budget is 4000 lines, so this runs one package at a time.

## Steps

1. **Go support in the judges plugin.** Branch `go-support` in `~/git/claude-plugins`.
   Comment judge default extensions gain `go`; test judge gains `*.go`, `_test.go` test files,
   and `func Test` names; the test rubric's Merge section mentions table-driven cases; README
   updated; plugin version bumped to 0.2.0 so `/plugin update` picks it up. Tests in
   `tests/run.sh`: a Go comment is judged, a Go test is listed and judged, and a Go test that
   the same diff removes and re-adds is skipped as moved. Verify with `tests/run.sh`, then by
   hand in prs with `judge-new-tests.sh <sha>^ <sha>` on a recent commit that added tests.
   Open a pull request to `CoProcure/claude-plugins`; it is not merged without the user.
2. **Turn the judges on in prs.** Branch `enable-judges` from `main`. Adds
   `.claude/settings.json`, updates the Comments and Tests sections of `CLAUDE.md` and any
   agent or skill text that restates them. Verify after the plugin update that an edit adding
   a restating Go comment is refused, and `~/.claude/comment-judge.log` shows the prs file.
3. **Tidy comments and tests, one package group per branch.** Each branch deletes or rewrites
   comments per the comment rubric and acts on agreed test verdicts, keeping `make test`,
   `go vet`, and `gofmt` clean. Groups, which touch separate files and can run in parallel:
   - `tidy-host`: `internal/...` and `main.go`.
   - `tidy-pull-requests`: `plugins/pullrequests/...`.
   - `tidy-workflows`: `plugins/workflows/...`.
   - `tidy-events-and-watcher`: `plugins/events`, `plugins/watcher/...`.
   - `tidy-tickets`: `plugins/tickets` and `docs/writing-a-plugin.md` together, because
     `guide_test.go` requires the guide to quote the package verbatim.
   Each report lists the tests deleted or merged with the judges' reasons, so the user can
   check that nothing real was lost.

## Risks

- **The judges cut real coverage.** Acting only on tests both judges reject limits this, and
  each report lists what went; the code-reviewer checks one branch's deletions before the rest
  land.
- **Go doc comments on exported names go away.** The strict rubric deletes them, and nothing in
  the build requires them. This is the user's chosen standard.
- **The plugin change waits on review in a shared repository.** Steps 2 and 3 do not depend on
  it being merged: step 3 runs the hook by hand from the `go-support` worktree, and step 2's
  live check waits for the update.
