---
title: Release stewardship before v0.8.0
status: closed
tags: [release]
created: 2026-12-08
updated: 2026-12-08
---
# Release stewardship before v0.8.0

Plan: plan/2026-12-08-release-stewardship. All work is on local main (fa2114f..33ff39e, 25 commits), not pushed.

## What was built

An audit of everything since v0.7.2, followed by eight branches that each landed by fast-forward:
- **Shell:** commands stop after 2 minutes by default. `shell.RunUntilExit` and `RunInWithInputContext` exist for editors and claude. `shell.OpenURL` uses open on macOS and xdg-open elsewhere.
- **Events store:** it opens on first use, so `--setup` and `--once` write nothing. It deletes old events once a day, and an hour after a failed delete.
- **Feeds and loads:** `Feed.Poll` may return events together with an error, which shows as "Events failed" on the owning plugin's boards. Board loads are coalesced, so there is never more than one load at a time. `ToolResult.After` and `Host.OnShutdown` are new host API.
- **Watcher:** turns are cancelled on quit and limited to 10 minutes. The queue keeps 200 events, and the chat redraws only on change.
- **Workflow runs:** run events come from one feed named "workflows", with IDs that include the attempt. The provider gained `Run(run)`.
- **Pull requests:**
  - the CI and line-count queries use the board's ordering;
  - a single-row reload fetches less;
  - team members are cached for an hour;
  - a line comment is reported as `commented`.
- **Agent plugins:** apl setup checks, a backoff for failed login lookups, and caching for Claude session discovery.
- **Docs and consistency:**
  - `--scope user` everywhere;
  - plugin guide sections for the new host API;
  - a test that builds the host from every example in the starter;
  - `host.ResolvePath` for all path settings;
  - shared helpers: `plugin.TextColumn`, `ui.FirstLineOfText`, `plugin.ExecutableFinding`.

## Gotchas
- A command that may run for as long as the person takes must use `shell.RunUntilExit` or the context variant, not `shell.Run`.
- `window_command` must return once the window is open, because it keeps the 2-minute limit.
- The `ignored_events` board name for run events is `workflows`, not `workflows:<section>`.
- Run events only cover the 50 most recent runs per repository on each poll.

## Left for later
- A per-frame rendering cache for board cells and row heights. Measure before building it.
- Removing the events store migration code once no database built from main remains.
- Loading agent_plans checkouts in parallel.
- The Last run fallback keeps a run's status for up to an hour.
- Team members are re-listed hourly, because a Load cannot tell a manual refresh from an automatic one.
