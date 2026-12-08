---
title: Setup command
status: open
tags: [configuration, host]
created: 2026-12-08
updated: 2026-12-08
plan: plan/2026-12-08-setup-command.md
---
# Setup command

## What was built

`prs --setup` prints a report for a person or an agent to act on after installing or upgrading. It
writes the starter when no configuration file exists, and otherwise changes nothing. The report
has these groups: Problems, Warnings, Suggestions, Passed, and "Plugins that are off" with a
description of each. Each finding comes with a fix. It exits 1 when there is a problem.
`prs --reference` prints the commented starter. A configuration that does not load, or a plugin
setup that fails, is the one problem shown, and the checks are skipped.

## Key files

- `internal/plugin/checks.go`: `Check`, `Finding`, `Severity`, `Checker`, `Advising`, `AdviceSources`,
  `Described`, `ProgramFinding`, `Host.AddCheck` and `AddChecksOf`, the host's own `[editor]` and
  `[mcp]` checks, the time limit, and `WriteSetup`, the whole report.
- `plugins/pullrequests/github/checks.go`: gh sign-in, the readable repositories (with recently pushed
  repositories as candidates), and the review team.
- `plugins/pullrequests/checks.go`: `clone_root`, the clones, and wt.
- `plugins/workflows/github/checks.go`: the workflow repositories, and advice when gh is signed in.
- `plugins/agentsessions/claude/checks.go`: claude, `claude mcp get prs` against the tools URL, and advice.
- `plugins/watcher/claude/checks.go`: claude, and advice.

## Patterns and gotchas

- To add a check, implement `Checks() []plugin.Check` on a provider, or on anything the plugin builds,
  and call `host.AddChecksOf(value)` in `Setup`. Checks run only for `--setup`, concurrently, under
  `checkTimeLimit` (15 seconds).
- A plugin that is off can't run `Setup`. So its suggestions come from `Advising`, which its
  providers fill through `RegisterAdvice` from init. That keeps gh and claude out of the plugin packages.
- A new plugin should implement `Description()`. Otherwise it shows by name only.
- Use `shell.LookPath` to check for a program, so tests can replace it. `ProgramFinding` builds the
  usual finding.
- The `[mcp] address` check briefly listens on the port. A running prs makes it a warning.

## Next steps

- Possible: a `--setup` JSON output, if agents struggle with the text.
- The `setup-command` and `setup-checks` worktrees can be removed (`wt remove`).
