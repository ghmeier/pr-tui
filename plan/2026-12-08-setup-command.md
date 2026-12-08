---
title: Setup command
status: completed
tags: [configuration, host]
created: 2026-12-08
updated: 2026-12-08
next_step: Done. See handoff/2026-12-08-setup-command.
---
# Setup command

## Goal

An agent, or a person, runs `prs --setup` after installing or upgrading prs. It gets one plain-text
report that says whether the configuration file is valid, whether the machine has what each enabled
plugin needs (gh signed in, the repositories readable, claude on the PATH, the MCP server added to
Claude Code), and which plugins are available but off. Each problem comes with the fix in words an
agent can act on. The agent edits the file and runs `prs --setup` again until the report is clean.

Today the only help is `prs --init`, which writes a starter with placeholder repositories, and the
first startup error. Nothing checks the environment, and after an upgrade nothing says what is new.

## Approach

### The command

`prs --setup` is a flag, like `--init`, `--once`, and `--version`. It is read-only apart from one
thing: when no configuration file exists it writes the starter, as `--init` does, and says so. It
never rewrites an existing file, because the file is commented by hand and a TOML encoder would drop
the comments. The agent makes the edits.

It exits 1 when the report has a problem and 0 otherwise, so a script or an agent can loop on it.

`prs --reference` prints the commented starter to standard output whether or not a file exists, so
an agent can see every setting, including ones added since the file was written. The report ends by
pointing to it.

### The report

```
prs v0.4.0
Configuration: /Users/someone/.config/prs/config.toml (written from the starter just now)

Problems
  [github] repositories: gh cannot read your-organization/your-repository.
    Fix: list the repositories to show as "owner/name". Repositories you pushed to recently:
    acme/storefront, acme/billing.
Warnings
  [pull_requests] wt is not on the PATH, so the v key cannot check out a branch.
    Fix: install worktrunk (https://worktrunk.dev).
Suggestions
  [mcp] address is not set, so agents cannot read the board.
    Fix: set [mcp] address = "127.0.0.1:7341" and run claude mcp add --transport http prs http://127.0.0.1:7341/mcp
Passed
  gh is signed in as someone.
  [editor] code is on the PATH.

Plugins that are off
  workflows: boards of GitHub Actions runs. Needs [workflows] repositories.
  watcher: an agent that acts on board events. Needs [mcp] address and claude.

Every setting, with comments: prs --reference
```

When the file does not load or a plugin's setup fails, the report shows that one error (the messages
already name the table and key) under Problems, skips the checks, and exits 1. Fixing it and running
again reaches the checks.

### Host contribution: Check

A plugin registers checks in `Setup`. The host runs them only for `--setup`, concurrently, each on a
background goroutine with a time limit, and never during normal startup or `--once`.

```go
// Check tests something a plugin needs from the machine or an account, such as a command on the
// PATH or a repository the login can read. Only prs --setup runs checks.
type Check struct {
	Title string
	// Run runs on a background goroutine.
	Run func() []Finding
}

type Severity int

const (
	Passed Severity = iota
	Suggestion // nothing is wrong, but a setting or plugin would help on this machine
	Warning    // a feature will not work, but prs starts
	Problem    // prs will not start or its main board will not load
)

type Finding struct {
	Severity Severity
	// Text says what was found, naming the table and key when a setting is involved.
	Text string
	// Fix says what to change, in words an agent can act on. Empty for Passed.
	Fix string
}

func (host *Host) AddCheck(check Check)
func (host *Host) RunChecks() []Finding   // or a report writer; the implementer picks the shape
```

The list of plugins that are off comes from an optional interface that a registered plugin may
implement, so plugins that do not describe themselves still work:

```go
// Described is a plugin that can say what it adds and what it needs, for prs --setup's list of
// plugins that are off.
type Described interface {
	Description() string
}
```

A plugin that is off can also look at the machine and suggest turning itself on, through a second
optional interface whose real uses arrive in step 2 (for example, claude is on the PATH and
`agent_sessions` is off):

```go
// Advising is a plugin that, while it is off, can suggest turning it on. Advice runs on a
// background goroutine, only for prs --setup.
type Advising interface {
	Advice() []Finding
}
```

The host adds its own checks for the settings it owns, including a suggestion to set `[mcp] address` when it is empty: the `[editor]` command and `text_command`
executables are on the PATH, and the `[mcp] address` port is free (a warning, since a running prs
holds it).

### Checks each plugin adds (step 2)

| Owner | Checks |
| --- | --- |
| `plugins/pullrequests/github` | gh is on the PATH and signed in (problem); each `[github] repositories` entry is readable (problem, with recently pushed repositories as candidates); `review_team` exists and is readable with the read:org scope (warning) |
| `plugins/pullrequests` | `clone_root` exists (warning); wt is on the PATH (warning, the `v` key) |
| `plugins/workflows/github` | gh signed in; each repository readable (problem) |
| `plugins/agentsessions/claude` | claude is on the PATH (problem); the `window_command` executable is on the PATH (warning) |
| `plugins/watcher/claude` | claude is on the PATH (problem); `claude mcp get prs` exists and points at `[mcp] address` (warning, with the `claude mcp add` command as the fix) |

Every plugin gets a `Description`. The GitHub vocabulary stays in the GitHub packages, and the claude
commands stay in the claude packages.

No configuration keys are added.

## Steps

### 1. Host checks and `prs --setup` — done, fast-forwarded to `main` at `74c2436`

Branch `setup-command` from `main`. `Check`, `Finding`, `Severity`, `AddCheck`, `Described`, the
report, `--setup` and `--reference` in `main.go`, writing the starter when the file is missing, the
host's own checks for `[editor]` and `[mcp]`, and the exit code. Tests in `internal/plugin` with fake
plugins (checks run and are grouped by severity, a failed setup skips checks, plugins that are off
are listed with their description) and in `main_test.go` (a missing file is written and reported).
README: a "Setting up" section that says to run `prs --setup` after installing and after each
upgrade, including a sentence an agent can be given. Verify with `go run . --setup --config <temporary
file>` against a missing file, the starter, and a real configuration.

### 2. Plugin checks, descriptions, and advice — done, fast-forwarded to `main` at `fa2114f`

Branch `setup-checks` from step 1. The checks in the table above, `Advising` and its uses for plugins that are off, with provider tests that replace
`shell.Run` and assert the exact command lines and the parsing of canned output, and a
`Description` for every plugin, including `plugins/tickets` and its guide blocks. Verify with
`go run . --setup` against a real configuration and against the starter.

## Risks

- **Slow or hanging checks.** gh and claude can be slow or prompt. Each check gets a time limit and
  the report says which check timed out. Step 1 builds this into the host with a fake slow check.
- **Noise after upgrades.** Listing every plugin that is off on every run may be noise for someone
  who chose not to use them. It is one line each; revisit if it grows.
- **Only the first configuration error is shown.** Setup stops at the first error. Collecting all
  of them would change every plugin's `Setup`; the agent's loop of fix and run again covers it.

## Notes and decisions

- 2026-12-08: Step 2 landed. The `claude mcp get prs` check lives with agent sessions, not the watcher,
  because the watcher passes its own `--mcp-config`; the entry is what lets a person's own sessions
  read the boards and answer through `reply`. Identical findings are reported once. The workflows
  `ProviderFactory` now takes the repositories so its provider implements `plugin.Checker` like the
  others. Left alone: the two GitHub packages repeat a small "can gh read each repository" loop,
  because sharing it would need a GitHub-aware package outside the provider packages.

- 2026-12-08: Step 1 put the whole setup report in the host as `plugin.WriteSetup`; `main.go` only
  prints the version and wires the flags. Providers will hand checks to the host through an optional
  `plugin.Checker` interface rather than a method on each Provider, so fakes need no change. Providers
  register advice with their plugin from init, so plugin packages stay free of gh and claude.

- 2026-12-08: Approved. A flag, not a subcommand. The report gains a Suggestions group alongside
  the fixes. Each step is verified locally and fast-forwarded into `main`; no pull requests.

- 2026-12-08: The command reports and the agent edits, so the hand-written comments in the file
  survive. Writing the starter when the file is missing is the one exception.
