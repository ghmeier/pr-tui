# CLAUDE.md

Guidance for Claude Code when working in this repository.

## What this is

`prs` is a terminal board for monitoring work, written in Go with
[Bubble Tea](https://github.com/charmbracelet/bubbletea). Its first board lists open pull
requests across configured repositories and lets you read diffs, comment, and act on them.
Everything a person can vary lives in a configuration file, and features are plugins.

## Commands

```bash
make test                          # go test -race ./...
make install                       # builds to ~/.local/bin/prs
go vet ./... && gofmt -l .         # both must be clean before a commit
go test ./internal/plugin/ -run TestName   # one package or one test while iterating
go run . --config <file> --once    # print every board and exit; read-only
git tag v0.2.0 && git push origin v0.2.0   # release: builds binaries and updates the Homebrew tap
```

Never run a bare `go build ./...` or `go build .` in the repository: it writes a `pr-tui`
binary into the working tree. Use `make install`, or pass `-o` with a path outside the
repository.

## Architecture

```
main.go                        flags, configuration, wiring; nothing else
internal/config                the TOML file: top-level settings, strict per-table decoding, --init
internal/plugin                the host: plugin registry, boards, columns, actions, screens, facets, tabs
internal/ui                    styles, segments, and text helpers shared by everything
internal/shell                 runs external commands; tests replace shell.Run
internal/registry              the provider registry that each plugin with providers holds
plugins/pullrequests           the pull request board, its diff and description screens, and the Provider interface
plugins/pullrequests/github    the GitHub provider; the only package that runs gh
plugins/pullrequests/pullrequeststest  a small fake provider for tests of plugins that extend the pull request board
plugins/workflows              the workflow runs plugin: one board per configured section, its run screen, and the Provider interface
plugins/workflows/github       the GitHub Actions provider; the only other package that runs gh
plugins/events                 the events plugin: a board of the latest events that boards and plugins report
plugins/watcher                the watcher plugin: wakes an agent on board events, its loop, and the Provider interface
plugins/watcher/claude         the Claude provider; the only watcher package that runs claude
plugins/tickets                the example plugin from the guide; ships disabled, built from main.go
docs                           the guide to writing a plugin; its code blocks are plugins/tickets
```

A plugin is a package that registers itself from `init()` and is switched on by the
`plugins` list in the configuration file. In `Setup(host)` it reads its own configuration
table and registers contributions. A plugin is not the same thing as a tab, because a
contribution can target a board that another plugin owns:

| Contribution | What it is |
| --- | --- |
| Board | A tab, or one pane of a tab that several boards share through `Board.Tab`. The plugin supplies how to load rows, the columns, actions, and filter facets. The host owns the table, cursor, filter menu, refresh, status line, confirmation prompt, and tabs. |
| Column | A column on any board, with an optional background loader that delivers values keyed by row. |
| Action | A key on a board's rows. It returns an `Effect` that describes what to do (notice, confirmation, command, refresh, screen) and the host carries it out. |
| Screen | A full-screen view that an action opens, such as the diff view. A screen keeps the `Selection` it was opened with and calls `selection.Run(effect)` to have the host do something for that board: set a notice, ask, run a command, refresh, or open another screen. |
| Facet | A way of narrowing a board's rows, shown in the filter menu. |
| Tool | Something an agent can call through the local MCP server that `[mcp] address` switches on. `Run` reads the boards through `ToolCall.Rows` on the update loop, and slow work goes in the result's `Command`. A tool offers a plugin's data and actions to agents, so it belongs to the plugin that owns them. |
| Feed | A source of events that has to be polled, such as the list of what happened on a pull request. `Poll` returns what the source lists now, and the host delivers each event ID once, taking the first poll as the baseline. `host.PollFeed` polls at once, such as through `Effect.After` for an action whose result shows in the feed. |
| Event | What happened, with an optional `ID` and `Actor`. Use `Board.Changes` for a change in state between two loads, such as CI or conflicts; a `Feed` for things people did that the source lists with ids, such as comments; and `host.Publish` for what the plugin itself knows just happened. Plugins receive events through `host.Subscribe` on the update loop. |

Where plugin code runs matters. `Board.Load`, each column `Fetch`, `Effect.Command`, and
`Feed.Poll` run on background goroutines. `Column.Load`, `Cell`, `Facet.Value`, `Action.Run`, and `Tool.Run` run on the
update loop and must return quickly. State shared between the two kinds needs a lock; prefer
putting what a cell needs on the row. `Selection.Data` is a copy and is safe anywhere.

A plugin that adds a column or action to another plugin's board checks
`host.Enabled("<plugin name>")` first, so it still starts when that plugin is switched off.
Rows are matched across plugins through the owning plugin's exported row type, for example
`row.(pullrequests.Row).PullRequest.HeadBranch`.

The guide in `docs/writing-a-plugin.md` quotes `plugins/tickets` verbatim. When you change that
package, copy the change into the guide's matching blocks; the test in
`plugins/tickets/guide_test.go` fails when a block differs from its file.

A provider is a data source behind a plugin. The pull request plugin only talks to its
`Provider` interface, and a provider registers with the plugin that consumes it.

### Boundaries to keep

- Only the GitHub provider packages, `plugins/pullrequests/github` and `plugins/workflows/github`,
  may run `gh` or know GitHub's API shapes and vocabulary. `plugins/pullrequests` and
  `plugins/workflows` use their own neutral types for things like CI state and run status.
- `internal/plugin` and `internal/ui` know nothing about pull requests or any other plugin.
- A plugin may import another plugin's package only for its exported row and domain types,
  in order to add a column or an action to that plugin's board.
- Anything generic about a board (table layout, cursor, filtering, refresh) belongs in the
  host, so that every board gets it.

## Configuration

The file is `~/.config/prs/config.toml`, or the path given by `--config`, `$PRS_CONFIG`, or
`$XDG_CONFIG_HOME`. The top level holds `plugins`, `refresh_interval`, and `[editor]`.
Every other table belongs to exactly one plugin or provider, which decodes it strictly
through `host.Section`. An unknown key or table is an error that names the file once.

- Never compile in a personal preference: a repository, organization, team, username,
  editor, or path. Add a setting, give it a neutral default, and document it in the starter
  file in `internal/config` and in the README.
- Credentials never go in the file or the code. Providers use the login of the tool they
  call, such as `gh`.
- A new setting gets a validation error in plain language that names the table and key, and
  a test for the accepted and rejected forms.

## Conventions

**Names.** Spelled out and descriptive, matching the surrounding code: `pullRequest`,
`repository`, `configurationPath`. No abbreviations and no invented shorthand.

**Comments.** Code has no comments by default, including doc comments on exported names.
Keep a comment only when it states what a reader could not learn from the code: surprising
behavior of an external tool or service that the code works around, a rule decided outside
the code, or a `TODO` with a ticket. If code needs explaining, rename or restructure it. The
comment judge from the `judges` plugin enforces this rubric on every edit.

**Changes.** Move code rather than rewrite it when restructuring. Export only what another
package uses. Prefer extending the host or an existing helper over adding a parallel one.

**Tests.**
- Each test states one invariant and is named by subject and expected behavior, such as
  `TestFilterMenuTogglesTheRepositoryUnderTheCursor`.
- Arrange, act, and assert are separated by blank lines.
- A test earns its place by catching a realistic regression no other test catches. Do not
  add a negative twin to a positive test unless the change alters that side of the
  condition, and fold tests that differ only in inputs into one table-driven test.
- Assert against the fixture's own values, never a re-typed literal.
- Shared setup goes in a small helper, or in a test-support package (`configtest`,
  `plugintest`) when several packages need it.
- Host behavior is tested in `internal/plugin` with fake plugins and rows. Plugin tests cover
  only what is specific to the plugin, driving the real host with a fake provider. Provider
  tests replace `shell.Run` and assert the exact command lines and the parsing of canned
  responses.
- Tests never call the network or the real `gh`.
- The test judge from the `judges` plugin reviews the tests a branch adds when its pull
  request is opened, and refuses the ones its rubric says to delete or merge.

**Verifying against real data.** `go run . --config <temporary file> --once` is read-only
and safe. Do not press keys that change real pull requests (`d`, `e`, `m`, posting a
comment, saving a description) while verifying; cover those with tests.

## Working here

- Plans, research, and handoffs are written with `apl` (the `agent-plan:apl` skill) into
  `.apl/`, named `<type>/<YYYY-MM-DD>-<slug>`.
- Worktrees are managed with [worktrunk](https://worktrunk.dev): `wt switch --create <branch>`.
- Larger work follows the `project-lead` skill, which delegates to the `implementer`,
  `refactorer`, and `code-reviewer` agents.
- Commit messages and pull request descriptions are prose a reviewer skims: what changed
  and why, in plain language.
