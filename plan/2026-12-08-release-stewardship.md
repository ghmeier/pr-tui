---
title: Release stewardship before v0.8.0
status: completed
tags: [release]
created: 2026-12-08
updated: 2026-12-08
next_step: Done. See handoff/2026-12-08-release-stewardship.
---
# Release stewardship before v0.8.0

## Goal

Fix the bugs, inconsistencies, and costly work found in an audit of everything since v0.7.2 (event feeds, the SQLite events store, watcher upgrades, `prs --setup`) so the release is solid. Five read-only Opus audits covered the host, events and watcher, pull requests, workflows and the agent plugins, and cross-plugin consistency. `go vet`, `gofmt`, and `go test -race ./...` (1529 tests) are clean. Nothing found blocks the release; everything below is should-fix or a cheap nit.

## Approach

Seven branches. Each leaves the tool working and is verified with `go vet ./... && gofmt -l . && go test ./...` plus a read-only `--once` run where it applies.

Order: A1 first (others use its shell API). B, D, F run in parallel with A1 (disjoint files). A2 after A1. C after A2. E after A1. G last (touches settings across plugins).

### A1 `steward-shell-timeouts` (internal/shell, three plugins' open actions)
- `shell.run` uses `exec.CommandContext` with a 2-minute default timeout, so a hung `gh` cannot stop a board's refresh or a feed's polling forever. Add a context-taking variant for callers that need cancellation or a different limit.
- Add `shell.OpenURL(url) error` (`open` on macOS, `xdg-open` elsewhere). Use it in pullrequests (actions.go:138, :319, which today drop the error), workflows runsboard.go:153, tickets board.go:66. Copy the tickets change into docs/writing-a-plugin.md.
- Tests: a command past its timeout returns an error naming the timeout; OpenURL picks the program by GOOS (inject GOOS through a variable).

### A2 `steward-feed-errors-and-load-coalescing` (internal/plugin, plugins/pullrequests/feed.go)
- `Feed.Poll` may return events together with an error. The host delivers the events and shows the error on the owning plugin's board status line the way a failed load shows "Refresh failed". Update the `Feed.Poll` doc comment (also fixes its bad wrap).
- Real use: `pollTimeline` runs repositories concurrently and returns the events of the ones that succeeded with a joined error naming the ones that failed.
- Coalesce loads: when a board is loading, a refresh request sets a reload-again flag and one more load starts when the current one finishes (same pattern as the feeds' `pollAgain`).
- Small host fixes: a confirmed effect with no Command does not leave "Working…" (model.go:924); `finishLoad` uses `m.now()`; `Publish` drops batches when there are no subscribers; remove the stale first line of the `rowHeights` comment.

### B `steward-events-store-lazy` (plugins/events)
- Open the store, migrate, and prune on first use (first Load, record, or search) instead of in Setup, so `--setup` and `--once` write nothing. Also prune once a day while running, from a background command.
- Keep the migration code for databases built from main.
- `search_events` description: case is ignored for ASCII letters only.
- Tests: Setup creates no file; first load creates and prunes.

### C `steward-pull-request-fixes` (plugins/pullrequests, its github provider)
- Add `orderBy: {field: UPDATED_AT, direction: DESC}` to `lineCountsQuery` and `ciStatesQuery`, so they cover the same 100 pull requests as the board.
- A single-row reload fetches line counts and CI only for the repositories in the given rows.
- The review team setup check checks every distinct owner; fix its comment.
- List team members once per owner and keep them, refreshed on a manual refresh only.
- `reviewVerb` uses `ReviewState.label()`; drop the redundant cut in checks.go; `enable_auto_merge` tool polls the timeline like the `m` key; bound the diff cache to pull requests still on the board.
- Line comments: per the user's answer (see decisions).
- README: document the 100 open pull request limit per repository, list the pull request event kinds, and correct the bot sentence.

### D `steward-workflows-fixes` (plugins/workflows, its github provider, agentsessions plugin.go)
- `start_workflow`: fill an omitted input with its default before calling the provider.
- "Last run" fallback: remember the answer per workflow, re-ask only when a newer run appears, and bound concurrency like agentplans' `concurrentLookups`.
- Workflow list cache expires after 15 minutes and is cleared by a manual refresh.
- Run screen header takes its status from the loaded run on reload.
- agentsessions: register the `window_command` check only when `start_session` exists.
- Neutral wording in the workflows and agentsessions plugin descriptions.
- Run events: per the user's answer (see decisions).

### E `steward-watcher-fixes` (plugins/watcher, plugins/watcher/claude)
- Each turn runs under a context cancelled on quit and a turn timeout (10 minutes); a timed-out turn reports `watcher_failed`. No orphaned `claude -p` after `q`.
- Keep at most the newest 200 queued events; the prompt says how many older ones were dropped.
- Chat pane: rebuild only when a loop version counter or the width changes, not on every message; trim the replies cache to turns still kept.
- The Suggestions board refreshes only when suggestions change; fix the stale comments.
- README `p` row: a queued message starts at once on resume.

### F `steward-agent-plugins` (plugins/agentplans, plugins/agentsessions/claude)
- agentplans: setup checks for `apl` on the PATH and version 0.9.0 or later.
- Author lookups: treat 404 and 422 as unmatched; back off other failures for an hour; do not hold the mutex across gh calls.
- Session discovery: cache the transcript path per session, the scan by path, size, and modification time, and the repository name per directory.

### G `steward-docs-and-consistency` (README, internal/config starter, docs, shared helpers, settings paths)
- `claude mcp add --scope user` in the starter, the host's `[mcp]` advice, and the README.
- README tool table: add `list_workflows` and `start_workflow`.
- Plugin guide: short sections for events and feeds, tools, and setup checks; `Effect.After`; where Feed.Poll, Check.Run, Tool.Run, and subscribers run.
- A test that uncomments the starter's example tables and builds the host.
- One helper resolves `~` and relative paths against the configuration directory, used by `[events] database`, `[watcher] instructions_file`, `[agent_plans] repositories`, `[pull_requests] clone_root`.
- `[watcher] ignored_events`: `board = "workflows"` matches every `workflows:<section>` board; `--setup` warns about boards no plugin registers.
- Rename `ReplyKind` to `EventSessionReply`. Keep the event kind strings as they are.
- Shared helpers: one text column helper, a string `FirstLine`, export the host's executable check, export `Label()` and the default tiers from pullrequests, one repository parser.
- Wording: kitty `allow_remote_control` advice, starter `[tickets]` and `watcher` in the plugins example, notices without trailing periods, `suggest` returns an object.

## Risks

- A1's timeout could cut off a legitimately slow command (large diffs, `gh pr merge`). Two minutes is generous; the watcher turn uses its own longer limit.
- A2 changes the Feed contract (events with an error). Only the pull request feed exists, and it is updated in the same branch.

## Left for later

- Per-frame rendering cache for board cells and heights (host audit item 6). A larger refactor; measure first.
- Dropping the events store migration code.
- agentplans loading checkouts in parallel.

## Notes and decisions
- 2026-12-08: Audit run; plan drafted.
- 2026-12-08: User approved. Run events become a plugin-level Feed (D). A COMMENTED review with an empty body is reported as commented on the diff (C). Branches land by local fast-forward of main after verification; no pull requests, no pushes.
- 2026-12-08: D waits for A1 because both touch workflows/runsboard.go.
- 2026-12-08: B landed (411b650). The prune failure no longer blocks recording or loading; it shows on the Events board.
- 2026-12-08: A1 landed (3354117). The review caught that a 2-minute limit would kill editors, the text command, and claude turns; those use shell.RunUntilExit or RunInWithInputContext.
- 2026-12-08: F landed (9a4be4a).
- 2026-12-08: The README Events paragraph still has one overlong line; G rewraps it.
- 2026-12-08: A2 landed (84129b1). A feed failure does not replace the notice of a command still running.
- 2026-12-08: E landed (f02bb88). Added Host.OnShutdown and Model.Shutdown, called from main after the program ends, so the watcher can cancel its turn on quit.
- 2026-12-08: D landed (20eb2ef). Deriving the run screen header from jobs was wrong for multi-stage runs, so the Provider gained Run(run) and the screen reloads the run. Run events read the 50 most recent runs per repository, under board name "workflows". Left alone: the Last run fallback cache keeps a status for up to an hour, which only matters for a workflow outside the 100 most recent runs.
- 2026-12-08: C landed (ef04854). G landed (5f9d014): host.ResolvePath replaced Host.ConfigDirectory.
- 2026-12-08: An Opus code review of the landed work found nothing blocking. Its five findings landed as an extra branch, steward-review-fixes (33ff39e): the delete retry backs off an hour, a command that exits successfully while a child it started still holds its output no longer counts as failed, the chat follows after a height change, the window_command limit is documented, and the relay has a 5-minute limit.
- 2026-12-08: C added ToolResult.After to the host (used by enable_auto_merge). Team members are re-listed at most hourly, because a Load cannot tell a manual refresh from an automatic one.
