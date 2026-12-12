# prs

A terminal board for the work you are waiting on, built from plugins. The first board lists
open pull requests across the repositories you configure. It shows each one's review state,
CI status, lines changed, and requested reviewers, and lets you read diffs, comment, and act
on them without leaving the terminal. Each repository lists up to 100 open pull requests, the
most recently updated.

## Install

With [Homebrew](https://brew.sh), on macOS or Linux:

```
brew install --cask ghmeier/tap/prs
prs --init           # writes a starter configuration file to edit
```

This also installs [`gh`](https://cli.github.com), which the GitHub provider uses. Sign in
once with `gh auth login`. The `v` key also needs [worktrunk](https://worktrunk.dev) (`wt`);
everything else works without it.

Without Homebrew, download the archive for your machine from the
[releases page](https://github.com/ghmeier/pr-tui/releases), put `prs` on your `PATH`, and
install `gh` yourself.

## Setting up

Run `prs --setup` after installing and after every upgrade. It writes the starter configuration file
when there is none, checks the file and what the enabled plugins need from the machine and your
accounts, such as a signed-in gh, readable repositories, clones, and claude, and says what to fix.
It lists the plugins that are off with what each needs, suggests the ones this machine is ready for,
and exits with status 1 when it finds a problem. It changes nothing else: you or an agent edit the
file. To hand the job to an agent: "Run prs --setup, fix every problem it reports by editing the
configuration file it names, consult prs --reference for settings, and run it again until it reports
no problems."

## Configuration

`prs` reads a TOML file. Run `prs --init` to write a commented starter file and print its
path; it will not overwrite an existing file. The file is found at, in order: the
`--config <path>` flag, `$PRS_CONFIG`, `$XDG_CONFIG_HOME/prs/config.toml`, and
`~/.config/prs/config.toml`.

```toml
plugins = ["pull_requests"]        # the plugins to enable, in order; default ["pull_requests"]
refresh_interval = "3m"            # a Go duration, at least 1s; default 3m

[editor]
name = "VS Code"                   # shown in the help line; default "VS Code"
command = "code"                   # default "code"; a string is one executable, spaces included
# command = ["code", "--reuse-window"]   # or a list: the executable, then its arguments
# text_command = ["kitty", "@", "launch", "--type=window", "--location=vsplit", "--cwd=current", "--wait-for-child-to-exit", "nvim"]

[pull_requests]
provider = "github"                # only "github" is supported; default "github"
clone_root = "~/git"               # default "~/git"; a clone lives at <clone_root>/<name>
order = ["my_drafts", "my_awaiting_review", "my_reviewed", "review_requested", "others", "others_drafts"]   # default []
agent_tiers = ["my_drafts", "my_awaiting_review", "my_reviewed"]   # the default; the tiers agents may change

[github]                           # the settings of the provider named above
repositories = ["acme/storefront", "acme/billing"]   # required; owners may differ
review_team = "engineering"        # optional

[agent_plans]                      # read only when "agent_plans" is in plugins
repositories = ["~/git/storefront", "~/git/billing"]   # required; checkouts that contain a .apl directory
provider = "github"                # only "github" is supported; default "github"

[agent_sessions]                   # read only when "agent_sessions" is in plugins; every key is optional
provider = "claude"                # only "claude" is supported; default "claude"
relay_model = "haiku"              # the model that relays a message to a session; default "haiku"
# window_command = ["kitty", "@", "launch", "--type=tab", "--cwd={directory}", "/bin/zsh", "-lic", "exec \"$@\"", "zsh"]   # opens a window for start_session; default off

[watcher]                          # read only when "watcher" is in plugins; needs [mcp] address
provider = "claude"                # only "claude" is supported; default "claude"
model = "sonnet"                   # the model that runs each turn; default "sonnet"
effort = ""                        # low, medium, high, xhigh or max; default "", which passes no flag
max_turns_per_hour = 30            # default 30, at least 1
tiers = ["my_drafts", "my_awaiting_review", "my_reviewed"]   # the watcher's scope; this is the default
ignored_events = [                 # events that never wake it; this is the default
  { board = "pull_requests", kind = "opened" },
  { board = "pull_requests", kind = "left" },
  { board = "pull_requests", kind = "closed" },
]
instructions_file = ""             # more instructions, read again every turn; default ""
instructions = ""                  # added to the watcher's own instructions; default ""

[events]                           # read only when "events" is in plugins; every key is optional
database = ""                      # default "", which is $XDG_STATE_HOME/prs/events.db or ~/.local/state/prs/events.db
keep_days = 30                     # events older than this are deleted when the history is first used and once a day after; 0 keeps them forever

[workflows]                        # read only when "workflows" is in plugins
repositories = ["acme/storefront", "acme/billing"]   # required; owner/name

[mcp]                              # optional; see "Tools for agents"
address = "127.0.0.1:7341"         # a loopback host and a port; default "", which serves nothing
```

The repositories and the review team belong to the provider, so they live in the table named
after it. Without `review_team`, the `t` key is disabled and no team is highlighted or counted
as waiting on you.

A path in the file, which is `clone_root`, an `[agent_plans]` repository, `[watcher] instructions_file`,
and `[events] database`, may start with `~` for your home directory. A relative one is from the
directory of the configuration file, not the directory `prs` was started in.

By default, writing a comment, a review, or a description hands the whole terminal to `$VISUAL` or
`$EDITOR`. Set `text_command` to run a command beside prs instead, so the diff stays visible
and usable while you write. The file's path is added as the last argument, and prs reads the file when the
command exits. With kitty, the example above opens a split next to prs. Turn on remote control over a socket
in `kitty.conf` and restart kitty:

```
allow_remote_control socket-only
listen_on unix:/tmp/kitty
```

Use a socket rather than `allow_remote_control yes` alone: without one, `kitty @` talks to kitty
through the terminal that prs is reading keys from. `--location=vsplit` splits only in kitty's
Splits layout (`enabled_layouts splits`). Other terminals can use a wrapper script that opens a
pane and waits for the editor to exit.

A mistake in the file, such as an unknown key or a repository not written as `owner/name`,
is reported at startup with the file, the table, and the key.

## Use

```
prs                    # interactive board
prs --once             # print every board and exit
prs --bots             # start on bot-authored pull requests
prs --repo storefront  # start with only this repository selected, as a name or owner/name (repeatable)
prs --config <path>    # use a configuration file at this path
prs --init             # write a starter configuration file
prs --setup            # check the configuration and the machine; exits 1 on a problem
prs --reference        # print the commented starter, which shows every setting
prs --version          # print the version
```

The State column uses these marks:

| Mark | Meaning |
| --- | --- |
| 📝 | Draft |
| ✅ | Approved |
| ❌ | Changes requested |
| ✋ | Someone else's pull request with a review requested from you or the team |
| ♻️ | In the merge queue |
| ⏩ | Auto-merge enabled |
| 💥 | Merge conflicts with the base branch |
| 🟢 / 🔴 / 🟡 | CI passing / failing / running |
| 💡 | The watcher suggests marking it ready or merging it. Needs `watcher`. |

The board's Branch column shows each pull request's head branch, and the Base column the branch it merges into.

By default the board lists pull requests by last update. `order` arranges it by tiers instead, from first to last, and a pull request goes in the first listed tier that fits it. One that fits none of the listed tiers comes last, and within a tier the order is by last update. An unknown or repeated name is an error.

| Tier | Pull requests it holds |
| --- | --- |
| `my_drafts` | Yours, still a draft |
| `my_awaiting_review` | Yours, ready, with no approval or requested changes yet |
| `my_reviewed` | Yours, ready, approved or with changes requested |
| `review_requested` | Someone else's, ready, with a review requested from anyone |
| `others` | Someone else's, ready (after `review_requested`, only those without a request) |
| `others_drafts` | Someone else's, still a draft |

Whatever the order, a pull request stacked on another one (its base branch is the other's head branch) is listed right after its parent. With `agent_plans` on, pull requests linked to the same document are kept together within their tier.

Board keys:

| Key | Action |
| --- | --- |
| `enter` | Diff view |
| `p` | Read or edit the description |
| `o` | Open in the browser |
| `v` | Check out the branch with `wt switch` and open it, with its changed files, in the configured editor |
| `d` | Mark a draft ready for review, or convert a ready pull request back to draft; the help line shows which |
| `t` | Request review: opens a list of the review team and its members, which you narrow by typing and pick with enter. The team is left out once it is requested, and so are the author and anyone already requested. A draft is marked ready for review first. Hidden when nobody is left to ask |
| `m` | Merge now (squash, after a confirmation, key `m`), or enable or disable auto-merge (squash, key `a`). A draft is marked ready for review first |
| `a` | Review: approve (`a`), request changes (`r`), or comment (`c`), written in your editor. It submits the pending comments you have collected in the diff view, after a confirmation, and the help line shows how many are pending. On your own pull request only a comment review is offered |
| `f` | Filter by repository and by people or bots: `j`/`k` move, `space` toggles, `1` to `9` toggle the first nine options, `b` switches people and bots |
| `tab` / `shift+tab` | Switch tabs, when plugins add more than one |
| `←` / `→` or `h` / `l` | Move between the boards that share a tab, such as the workflow sections |
| `r` | Refresh (also on the configured interval, every 3 minutes by default) |
| `q` | Quit |

Clicking a row selects it, and the mouse wheel moves the cursor. Columns whose values vary in
length, such as branches, reviewers, and tags, are cut short.

Copying works the same way everywhere. Drag the mouse over lines of a screen (the diff, description,
document, and run screens) to highlight them and copy them when you let go; the highlight stays
until the next key or click. Double-click a line of a screen, or a cell of a board, to copy just
that; a cell is copied in full, including text its column cuts short. A click without a drag copies
nothing, and board rows cannot be dragged over. While the app has the mouse, the terminal's own
selection is usually still available by holding shift (option in iTerm2), though that varies by
terminal and it spans the whole screen.

Diff view keys:

| Key | Action |
| --- | --- |
| `j` / `k` | Previous / next file |
| `←` / `→` | Choose the old or new side of a split row for the comment; shown only while the file is split |
| `↑` / `↓`, mouse wheel | Move the line cursor by a line |
| `pgup` / `pgdn`, `b` / `space` | Move the line cursor by a page |
| `s` | Toggle split and unified layouts; a file that was added or deleted opens unified, and the key changes only that file |
| `c` | Write a comment in your editor on the line under the cursor, then choose where it goes: post it now (`p`), add it to the pending review (`r`), or, when the agent sessions plugin finds a session working on the pull request, send it to that session (`s`) or, when the watcher plugin is on, to the watcher (`w`). Esc keeps the text for the next `c` on that line. Each file starts with a dim "whole file" row; `c` on it comments on the file as a whole, with the same choice as on a line, and comments already on the file show under that row. On a posted thread it replies, with the same choice minus the review (a reply is posted at once when nothing else is offered), and on a pending comment it edits it (saving nothing removes it) |
| `d` | Mark a draft ready for review, or convert a ready pull request back to draft; the help line shows which |
| `t` | Request review from the team or one of its members, as on the board; hidden when nobody is left to ask |
| `m` | Merge now (squash, after a confirmation, key `m`), or enable or disable auto-merge (squash, key `a`). A draft is marked ready for review first |
| `a` | Review: approve (`a`), request changes (`r`), or comment (`c`), written in your editor. It submits the pending comments you have collected in the diff view, after a confirmation, and the help line shows how many are pending. On your own pull request only a comment review is offered |
| `esc` / `q` | Back; asks first when comments are still pending, which stay pending if you go back |

In the diff view, dragging over lines (or double-clicking one) copies their code, without the
markers and line numbers, from the side of a split row where the drag started. Clicking a line
moves the cursor to it, and clicking a file in the list shows that file.

Pending comments are kept in memory, so they are lost when `prs` quits. They are posted together when
you submit a review with `a`.

The description view shows the description, then the pull request's conversation under a "Comments"
heading: the comments on the pull request and the text of submitted reviews, oldest first, each
headed by its author and age (and "approved", "requested changes", or "reviewed" for a review). The
comments load in the background, so the description appears without waiting for them. Line comments
are shown in the diff view instead.

Description view keys:

| Key | Action |
| --- | --- |
| `j` / `k` | Select the next or previous comment, and scroll to it; `k` from the first comment selects none. Scrolling with the arrow keys, the mouse wheel, `space`, `b`, `home`, or `end` does not change the selection |
| `↑` / `↓`, `pgup` / `pgdn`, `space` / `b` | Scroll by a line or a page; `home` and `end` go to the ends, and the status line shows which lines are on screen |
| `c` | Write a comment on the conversation in your editor. With a comment selected it is a reply: the editor opens with `@author` and the start of that comment quoted, as the quote reply on github.com does. A conversation has no threads, so the reply is a new comment. Saving asks where it goes: post it to the pull request, or hand it to another plugin's action when one is offered, such as sending it to the watcher (`w`) when the watcher plugin is on. Escaping that question keeps the text for the next `c` on the same comment |
| `e` | Edit the title and the description in your editor: the title on the first line, a blank line, then the description. Saving changes either or both; an empty title is refused. Comments are not part of what you edit |
| `d` | Mark a draft ready for review, or convert a ready pull request back to draft; the help line shows which |
| `t` | Request review from the team or one of its members, as on the board; hidden when nobody is left to ask |
| `m` | Merge now (squash, after a confirmation, key `m`), or enable or disable auto-merge (squash, key `a`). A draft is marked ready for review first |
| `a` | Review: approve (`a`), request changes (`r`), or comment (`c`), written in your editor. It submits the pending comments you have collected in the diff view, after a confirmation, and the help line shows how many are pending. On your own pull request only a comment review is offered |
| `esc` | Back |

## Agent plans

The `agent_plans` plugin adds a board of the `apl` documents (plans, research notes, and handoffs)
in your local checkouts, newest first, with the pull request numbers each document mentions, its
tags, and its author (whoever first added it to the docs branch, read with git from the checkout's
`.apl` directory; blank when git cannot say). The author is shown as the account the pull request
board shows, which the `github` provider looks up with `gh` from the checkout's `origin` remote,
once per author until `prs` restarts; an author GitHub cannot match, or any author when the lookup
fails, shows the name git records. It needs `apl` on your `PATH` and is off until you add
`"agent_plans"` to `plugins`. Each entry of `repositories` must be a directory with a `.apl`
directory inside, and two entries cannot have the same directory name, because the name is how the
board tells repositories apart. The filter menu (`f`) narrows by repository, type, and status; it
starts on plans only. `enter` reads the selected document as rendered markdown (front matter left
out), and `v` opens its file in your configured editor, from the board or from the document. `s`
changes the selected document's status, from the board or from the document: it asks in the status
line which of the statuses its type allows to set (press the key shown, the first free letter of the status such as `d` for draft, or `esc` to
cancel) and runs
`apl set <document> --status <status>` in the document's checkout. That needs apl 0.9.0 or later;
the rest of the board works with older versions. On a terminal at least 100 columns wide the
document also shows its notes, the newest first, in a panel on the right (`apl log <document> -m
"…"` records one, which needs apl 0.11.0 or later); the wheel over the panel scrolls the notes.
When `pull_requests` is on too, its board gets a `Plan` column with the title of the document linked to each pull request's branch with `apl link
<document> --branch <name>`, and `+N` when more documents are linked.

When `agent_sessions` is on too, a document that a live agent session has mentioned gets a 🤖 at the
end of its Status column, and `c` messages that session, from the board or from the document. When
`watcher` is on too, `C` writes the same message and queues it for the watcher instead, from the
board or from the document.

## Agent sessions

The `agent_sessions` plugin finds the live Claude Code sessions (the ones `claude agents` lists)
that are working on each pull request, and sends them a message. It is off until you add
`"agent_sessions"` to `plugins`, it needs `claude` on your `PATH` and logged in, and it adds to the
pull request board when `pull_requests` is on, and to the plans board when `agent_plans` is on.

A pull request with one or more matching sessions gets a 🤖 at the end of its State column. A
session matches a pull request when it has mentioned the pull request's address (prs reads the last
2 MiB of the session's transcript under `~/.claude/projects`), or when it is on the pull request's
head branch in a checkout of the same repository. A session in a worktree counts as a session of the
main checkout. On the plans board, a document is marked when a session in a checkout of the same
repository has mentioned its `.apl` path; `c` there names the document, its file, its repository,
and its status.

`c` writes a message about the selected pull request in your editor, opened on a few lines naming
the pull request, its address, and its branch, and sends what you save to the session. With several
matching sessions it asks which one first. Saving the text unchanged sends nothing. Claude Code has
no command to send a message, so prs runs a one-shot `claude -p` that can only call `SendMessage`,
on the model `relay_model`, which takes a few seconds. A session is addressed by its name, so a send
fails when two live sessions share one; rename one with `/rename`.

When the `[mcp] address` tool server is on, agents can also start a session with the `start_session`
tool, for a pull request, an apl document, or a repository, when no live session works on it. It opens
a new terminal tab in the checkout running an interactive `claude` session, with the agent's prompt and
a line saying how to answer `prs`. A pull request (`pull_request`, its address) uses its checkout
(`<clone_root>/<repository name>`) and the session name `<repository>-<number>`. A document
(`repository` and `file`, as the agent plans board names them) uses the checkout that holds it and
the name `<repository>-<file name without .md>`. A repository alone uses the checkout of any pull
request or document of that repository on the boards, and the name `<repository>-<month day>-<hour minute>`;
an unknown repository is refused with the names the boards have. Only pull requests are limited to
`agent_tiers`.
Opening windows depends on your terminal, so it is off until you set `window_command`: the command
that opens a window or tab. `prs` adds the session's command line at the end and replaces
`{directory}` in any argument with the checkout. The command must return once the window or tab is
open, as kitty's remote launch does, and not run until the session ends: `prs` stops a command that has
not returned after two minutes. For kitty, which needs remote control enabled in
`kitty.conf` (`allow_remote_control socket-only` with `listen_on`, as described under the editor
above):

```toml
[agent_sessions]
window_command = ["kitty", "@", "launch", "--type=tab", "--cwd={directory}", "/bin/zsh", "-lic", "exec \"$@\"", "zsh"]
```

kitty runs a launched command with its own environment, not your shell's, so a kitty started from
the Dock gives the session only the system `PATH`, and tools such as `gh` are not found. The last
four arguments run the session through your login shell, which reads your shell's startup files
first; use your own shell in place of `/bin/zsh`.

The tool refuses a pull request outside `[pull_requests] agent_tiers`, a pull request that a live
session already works on, and a second start for the same pull request within 10 minutes, because a
new session takes a while to show in the list.

## Workflows

The `workflows` plugin adds boards of CI/CD workflow runs across several repositories. It is
off until you add `"workflows"` to `plugins`, and it needs `gh` to be logged in, like the
pull request board. Every section is drawn side by side in one tab titled "Workflows", so you see
Deploys, CI, and the rest at once; with no sections, you get one section titled "Recent runs"
that lists every recent run of every repository. Use `←` / `→` or `h` / `l` to move between
the sections, and every other key applies to the section with the focus. Each section keeps its
own cursor and its own filters, and `r` reloads only the focused section. Sections sit in a
row when each can be at least 60 columns wide, and wrap onto further rows in a narrower terminal.

```toml
[workflows]
provider = "github"                # only "github" is supported; default "github"
repositories = ["acme/storefront", "acme/billing"]   # required; owner/name
# How often a runs or merge queue section refreshes while something in it is in progress. Otherwise
# sections refresh at the top-level refresh_interval, and so do tabs that are not on screen.
refresh_interval = "30s"           # a Go duration, at least 1s; default: the top-level refresh_interval
# Workflows an agent may start through prs's tools, by name or file name, in any of the
# repositories above. Empty, the default, allows none.
agent_workflows = ["migrate.yml"]

[[workflows.sections]]
title = "Deploys"                  # required, and different for each section
kind = "runs"                      # "runs" (default), "workflows", or "merge_queue"
workflows = ["Deploy CI", "deploy.yaml"]   # a workflow's name or its file name; default: all
status = ["queued", "running"]     # runs only: queued, running, succeeded, failed, cancelled
trigger = ["push"]                 # runs and workflows: push, pull_request, schedule, manual, merge_queue
repositories = ["acme/storefront"] # replaces the list above for this section
limit = 20                         # runs only: recent runs per workflow, or per repository; 1 to 100; default 20

[[workflows.sections]]
title = "Merge queue"
kind = "merge_queue"               # takes only title and repositories
```

A section of kind `runs` lists runs, newest first, with the status, repository, workflow, title,
how long ago it started, how long it took, branch, and trigger, so the parts that matter most
stay visible in a narrow pane. A section of kind `workflows`
lists the workflows themselves, with their cron schedules and the status of their latest run,
which fills in after the table appears. A section of kind `merge_queue` lists the pull requests in
each repository's merge queue for its default branch, repository by repository and front of the
queue first: whether their checks pass, the repository, the position, the pull request, its title,
its state, how long it has waited, GitHub's estimate of when it will merge (empty when GitHub has
none), and the author. It rejects `workflows`, `status`, `trigger`, and `limit`, and a repository
without a merge queue lists nothing. A section's filters combine: a run or workflow must
match the names, the statuses, and the triggers that the section lists.

Runs and workflows sections report an event when a run starts and when it finishes: `run_started`,
`run_succeeded`, `run_failed`, and `run_cancelled`, with who started the run. That covers deploys,
CI, scheduled jobs, and runs you start from `prs`. Events come from the 50 most recent runs of each
repository that a section covers, whatever its `status` filter and `limit`, under the board name
`workflows`, and once for each attempt of a run. See [Events](#events).

The `limit` is the number of recent runs fetched for each workflow the section names, in each
repository. A section that names no workflows fetches that many runs for each repository as a
whole, before its other filters apply. A name that matches no workflow in a repository is
skipped for that repository.

Status marks:

| Mark | Meaning |
| --- | --- |
| 🟢 | succeeded |
| 🔴 | failed, timed out, or failed to start |
| 🟡 | running |
| ⏳ | queued or waiting |
| ⚪ | cancelled |
| ⏭️ | skipped |

The checks mark of a queued pull request uses the same marks: 🟢 when its checks passed, 🔴 when
they failed, 🟡 while they run, and ⏳ when none have started. Its state reads `queued`,
`awaiting checks`, `mergeable`, `unmergeable`, or `locked`.

| Key | Action |
| --- | --- |
| `enter` | Open the run's jobs; on a workflow, the jobs of its latest run |
| `o` | Open the run, the workflow, or the queued pull request in the browser |
| `x` | On a workflow, fill in a form and start a manual run; on a finished run, run it again |
| `f` | Filter by repository and by workflow |

`x` on a workflow opens a form with the branch, which starts as the repository's default branch,
and then each input the workflow declares for manual runs, in the order the file declares them.
A workflow that cannot be started by hand says so instead. Starting a run never happens without
a confirmation: `enter` submits the form, and the board then asks you to confirm the branch and
the values before anything is started. The new run appears in a runs section when it next
reloads.

| Key in the form | Action |
| --- | --- |
| `↑` / `↓`, `tab` / `shift+tab` | Move between fields |
| `←` / `→` (also `h` / `l` outside text fields) | Cycle the options of a choice |
| `space` | Toggle a boolean |
| `enter` | Submit; a required field that is empty, or a number field that is not a number, is marked and nothing is submitted |
| `esc` | Cancel without starting anything |

`x` on a run that has finished offers to re-run its failed jobs (`f`, only when it failed) or all of its
jobs (`a`), and asks for a confirmation before doing either. A run that is still queued or running
only shows a notice.

On the jobs screen, `j`/`k` or the arrow keys move between jobs and show the steps of the
selected one, `o` opens the selected job in the browser, `r` reloads the jobs, and `esc` or
`q` goes back.

## Tools for agents

`prs` can serve its data and actions to Claude Code, and to any other client of the Model Context
Protocol, so that an agent reads the board as you see it and acts on it. It is off until
`[mcp] address` is set. The address must be on this machine: `127.0.0.1`, `::1`, or `localhost`,
with a port. The server runs while the board does, and `--once` never starts it. When the address is
already in use, `prs` starts without the server and says so in the status line.

```toml
[mcp]
address = "127.0.0.1:7341"
```

Add it to Claude Code with:

```sh
claude mcp add --transport http --scope user prs http://127.0.0.1:7341/mcp
```

`--scope user` adds it for every directory, which a session needs to use the tools and to answer a
message that `prs` sent it, wherever it runs. The server accepts only requests addressed to that host and
port, and refuses a request from a web page on another site.

The tools:

| Tool | What it does |
| --- | --- |
| `list_pull_requests` | The open pull requests on the board: repository, number, title, address, author, whether you are the author, draft, branches, review decision, conflict, auto-merge, requested reviewers, the tier the `order` setting places it in, every tier it is in (`tiers`), whether `agent_tiers` lets agents change it (`agents_may_change`), and the text of every column's cell. |
| `pull_request_conversation` | A pull request's description, its conversation, and its review comments. |
| `enable_auto_merge` | Turns on auto-merge with a squash commit. It refuses a draft, and a pull request outside `agent_tiers`. |
| `read_document` | An `.apl` document that the plans board lists, by `repository` and `file`: its type, title, status, tags, author, update date, the pull requests it mentions, and its text without front matter. Needs `agent_plans`. |
| `list_sessions` | The live agent sessions, with the pull requests and the `.apl` documents each has mentioned. Needs `agent_sessions`. |
| `message_session` | Sends a message to a session by its id. Needs `agent_sessions`. |
| `start_session` | Opens a new terminal tab with a session in the checkout of a pull request (in `agent_tiers`), an apl document, or a repository, when no live session works on it. Needs `agent_sessions` and its `window_command`. |
| `suggest` | Suggests that you mark a pull request ready or merge it, with a reason. Needs `watcher`. |
| `search_events` | Searches the history of board events kept on disk, newest first, by words in the summary or detail, board, kind, a start time (`since`, RFC 3339), and `limit` (default 50, at most 500). Needs `events`. |
| `list_workflows` | The workflows that can be started by hand in the configured repositories, with their inputs and whether agents may start them. Needs `workflows`. |
| `start_workflow` | Starts a manual run of a workflow, on a branch and with inputs. It only starts the workflows listed in `[workflows] agent_workflows`, and refuses any other. Needs `workflows`. |
| `reply` | A session's answer to a message from `prs`: it appears as a `session_reply` event. Needs `agent_sessions`. |

`[pull_requests] agent_tiers` is the hard limit on what any agent may change, whichever client calls the
tools: a tool that changes a pull request refuses one that is in none of the listed tiers, with an error
that names it. The tiers are the ones `order` uses (`my_drafts`, `my_awaiting_review`, `my_reviewed`,
`review_requested`, `others`, `others_drafts`), and a pull request counts when it fits any of them. It
defaults to your own pull requests, and widening it is a change to this one line. An empty list lets
agents change nothing. `list_pull_requests` shows `tiers` and `agents_may_change` for each pull request.

There is no tool to mark a pull request ready or to merge it. Those stay keys on the board. When
`[mcp] address` is set, every message that `prs` sends to a session ends with the line `To answer,
call the prs tool reply with session "<name>".`, so a session that has the server added can answer.

## Watcher

The `watcher` plugin runs an agent that wakes when boards report events and moves your pull requests
toward merging. It is off until you add `"watcher"` to `plugins`, and it needs `[mcp] address`, because
the agent reads and acts only through the tools that `prs` serves (see "Tools for agents"). It runs
`claude -p` with your `claude` login, on the model `model`, with those tools as the only ones it may
use. The first turn of a run of `prs` starts a conversation and later turns continue it, so the agent
remembers what it already told a session.

What it does on its own:

- When CI fails, a merge conflict appears, or changes are requested on a pull request, it messages the
  live session working on it, with what happened and what to look at, and asks it to answer with the
  `reply` tool.
- When a pull request of yours is not a draft, is approved, has CI passing and no conflict, and every
  review comment has been answered, it turns on auto-merge. When a reviewer approved but left comments, it
  messages the session to address them first.
- When a session answers with `reply`, it reads the answer and decides whether anything else needs doing.
- It only acts on pull requests in its tiers, which `[watcher] tiers` sets, and only reads the rest.

What it never does: mark a pull request ready for review, or merge one. `prs` has no tool for
either, and the agent is told to leave them to you. When a pull request looks ready for either, it
calls the `suggest` tool with a one-sentence reason. A suggestion shows as a 💡 in the pull
request's State column and as a row on the Watcher board, and you act on it with the pull request
board's own keys, `d` to mark it ready and `m` to merge. A suggestion clears itself when anything
happens to that pull request, including it leaving the board, and a new suggestion for the same pull
request and action replaces the old one. On the pull request board, `w` opens the suggestions for
the selected pull request with their reasons; the key is only offered while there is one. `C` writes
a message about the selected pull request in your editor, opened on the same few lines as `c` does
for a session, and queues it for the watcher, which reads it on its next turn; saving it unchanged
sends nothing. It works for any pull request, whether or not a session works on it, and on the plans
board with the lines that name the document, which the watcher reads with `read_document`.

Its scope is `[watcher] tiers`, by default your own pull requests. `[pull_requests] agent_tiers` is
the hard limit for every agent, so a tier listed in `tiers` that `agent_tiers` lacks can be read and
suggested for but not changed. A pull request outside `tiers` is only read, an event about it does
not wake the watcher, and `suggest` refuses it. The agent is told the tiers, and told that enabling
auto-merge also needs `agents_may_change` to be true. `effort`, when set, is passed to `claude` as
`--effort`. `instructions_file` names a file of more instructions, placed after the watcher's own
and before `instructions`. A leading `~` is your home directory and a relative path is from the
directory of the configuration file. It must exist at startup and is read again at the start of
every turn, so an edit applies to the next turn, and a turn fails if the file cannot be read then.

The watcher wakes on every event that boards and plugins report, such as workflow runs and a
session's reply, except its own and those `ignored_events` lists. Each entry is a table with a
`board`, a `kind`, or both; a missing one matches everything. By default it ignores a pull request
opening, leaving, and closing without a merge. Setting `ignored_events` replaces that list, and an
empty list ignores nothing. A pull request event wakes the watcher only while its pull request is in
`tiers`. A merged pull request wakes it when it was in `tiers` before it merged; one that was closed
without merging does not. Your own messages always wake it. It waits for 30 seconds without a new
event, then starts one turn with everything that arrived. If events keep arriving, it starts the
turn after 2 minutes anyway. It runs one turn at a time and holds events that arrive during a turn
for the next. `max_turns_per_hour` limits how many turns start in an hour; at the limit it says on
the Events board when the next turn may run. Each turn's result appears there too, as a
`watcher_turn` event with the agent's summary, or a `watcher_failed` event with the error. Add the
`events` plugin to see them.

The Watcher tab is split side by side. The chat is on the left, two thirds of the width, and the
suggestions are on the right, one third; on a terminal too narrow for two panes, the suggestions sit
below the chat. The chat has the focus when the tab opens, and it does not hold the keyboard: press
`enter` to start typing. It shows your messages and the watcher's replies, oldest first, with each
action the watcher took and whether it failed. Tools that only read are left out, and so are turns
that woke on events and found nothing to do. You type in the line at the bottom of the chat, and it
follows the newest message until you scroll up. The chat keeps the last 200 turns of this run of
prs. The suggestions list shows each suggestion: the pull request, such as `storefront #12`, and
`Suggests: mark ready` or `Suggests: merge` with the reason. When waking is paused, a row at the top
says so. Until you press `enter`, the chat behaves like any other pane: `←`/`→` move between the
chat and the suggestions, as on any tab with several boards, and `q` quits. While you type, every
key goes to the input, including `q`, `←`, and `→`; press `esc` to stop typing, and the draft stays
in the input.

| Key | What it does |
| --- | --- |
| `enter` | In the chat, start typing; while typing, send the message and keep typing. A message starts a turn at once, without the settling wait or the hourly limit, and the agent reads it as "The user says:" together with any queued events. On a suggestion, open its reason. |
| `↑`/`↓`, `pgup`/`pgdn` | Scroll the chat |
| `esc` | While typing in the chat, stop typing |
| `←`/`→` | Move between the chat and the suggestions, unless you are typing |
| `p` | On the suggestions, pause or resume waking. While paused a row at the top says so, events and messages keep queueing, and no turn starts. On resume, a queued message from you starts a turn at once, and queued events start one after the usual wait. |
| `x` | Dismiss the suggestion under the cursor |

A session can only answer when the `prs` server is added to it, as described in "Tools for agents".
Without it the agent still messages the session, but the session cannot reply.

## Events

Boards report what changed each time they refresh: a pull request opened, merged or closed,
approved, given changes to make, or whose CI failed or passed, among others. A person's comment or
review on a pull request, marking it ready or a draft, a review request, and auto-merge being turned on
or off are reported too, with who did them, and so are new commits pushed to it. A comment on a line of
the diff is reported as `commented`, and a review with text of its own as `reviewed`. Bots comment on
every push, so what a bot did on a pull request's timeline, such as commenting or reviewing, is left
out. Changes to the pull request itself are still reported when a bot is behind them: it opening,
new commits pushed to it, merge conflicts, and CI. The pull request board reports `opened`, `left`,
`merged`, `closed`, `ci_failed`, `ci_passed`, `approved`, `changes_requested`, `conflict`,
`conflict_resolved`, `ready_for_review`, `converted_to_draft`, `review_requested`,
`auto_merge_enabled`, `auto_merge_disabled`, `commented`, `reviewed`, and `pushed`; these are the
kinds that `ignored_events` takes for the `pull_requests` board. Runs and workflows sections report
`run_started`, `run_succeeded`, `run_failed`, and `run_cancelled`, with who started the run, under
the board name `workflows`.

The `events` plugin shows the latest 500 of them on an Events board, like a log: the newest is at
the bottom, and the cursor follows new events while it is on the last row. Each shows the time, the
board, and a one-line summary. It is off until you add `"events"` to `plugins`. Events are kept in
a SQLite file, so the history survives restarts, and `prs` processes that use the same file share
it. The `[events]` table sets `database`, the file's path (a relative path is from the
configuration file's directory; the default is `$XDG_STATE_HOME/prs/events.db`, or
`~/.local/state/prs/events.db`), and `keep_days`, how many days of events are kept (default 30;
`0` keeps them forever). Events older than that are deleted when the history is first used, which
is when the Events board first loads or an event is first saved, and once a day after. With
`[mcp] address` set, agents can search the whole history with the `search_events` tool, by words
in the summary or detail, board, kind, a start time, and a limit. The first load of a board only
sets the baseline, so nothing is reported for the pull requests that were already open when `prs`
started. Other plugins can subscribe to the same events through `Host.Subscribe`.

What the feeds report, which are the comments, reviews, and pushes on a pull request and the
workflow runs, is also caught up when `prs` starts again: it reports the events that were listed
while it was closed, from up to 24 hours back. To do that it saves, for each feed, which events it
had seen and when its last successful poll started, in a file in `$XDG_STATE_HOME/prs` (or
`~/.local/state/prs`). Each configuration file has its own saved state, named
`feeds-<twelve characters>.json` after a hash of the file's path, so `--config` and `$PRS_CONFIG`
do not share it. A feed with no saved state, or a file that cannot be read, starts from a
baseline as before. A change of state on a board, such as CI turning red, is not caught up. Run
with `--once`, `prs` neither reads nor writes the file.

The pull request, agent plans, and workflow boards also keep their rows from the last session, so
that `prs` shows them at once instead of "Loading…" and replaces them when the first load lands. The
status line then reads "saved 09:15 · refreshing…" until that load finishes, with the date when the
rows were saved on another day. A few columns keep their values the same way: the CI and line
counts of a pull request, the last run of a workflow, and the plan and session of an agent plan.
These are saved after each load that succeeds, in `boards-<twelve characters>.json` beside the feeds
file, and nothing in them is reported as a change. A file that cannot be read is ignored. Run with
`--once`, `prs` neither reads nor writes it.

## Extending

A plugin is a Go package, compiled in, that registers boards and may add columns and keys to
another plugin's board. It runs only when its name is in the `plugins` list. A provider is a
data source behind a plugin: the pull request plugin reads pull requests through a
`Provider` interface, and GitHub is one implementation of it.

[docs/writing-a-plugin.md](docs/writing-a-plugin.md) builds a small plugin step by step and
covers writing a provider. Its example, `plugins/tickets`, ships disabled; add `"tickets"`
to `plugins` to see it. `CLAUDE.md` describes the package layout and the conventions.

## Development

Requires Go.

```
make install   # builds to ~/.local/bin/prs
make test
```

To release, push a version tag. The release workflow builds the binaries, publishes a
GitHub release, and updates the Homebrew tap:

```
git tag v0.2.0
git push origin v0.2.0
```

The workflow needs a repository secret on this repository named `HOMEBREW_TAP_TOKEN`: a
fine-grained personal access token with read and write access to the contents of
`ghmeier/homebrew-tap`.
