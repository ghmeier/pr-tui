---
title: Event history on disk, log-tail events board, watcher chat keys
type: plan
status: completed
tags: [plugins, events, watcher]
next_step: Done. Not released yet.
created: 2026-12-07
updated: 2026-12-07
---

# Event history on disk, log-tail events board, watcher chat keys

## Goal

- Events survive restarts in a SQLite file, and an agent can search them with a `search_events` MCP tool.
- The Events board reads like `tail -f`: oldest at the top, newest at the bottom, and the cursor follows new events while it sits on the last row.
- The Watcher tab's help line stops repeating the tab bar's keys. In the chat, `enter` starts typing, `esc` stops typing, and `←/→` move between the chat and the suggestions like on any other tab.

## Approach

### Event store (plugins/events)

- Driver: `modernc.org/sqlite`, the pure-Go driver, because releases build with `CGO_ENABLED=0`. It adds a few megabytes to the binary.
- New `[events]` table:

```toml
[events]
# Where the event history is kept. Empty means $XDG_STATE_HOME/prs/events.db,
# or ~/.local/state/prs/events.db.
database = ""
# How many days events are kept. Older ones are deleted when prs starts. 0 keeps them forever.
keep_days = 30
```

- Table `events(id INTEGER PRIMARY KEY, time INTEGER (unix nanoseconds), board, row_key, kind, summary, detail)` with an index on time. WAL mode and a busy timeout, so two running copies of prs can share the file.
- The subscriber returns a command that inserts the batch and then refreshes the board (no file work on the update loop). `Load` reads the newest 500 rows from the database, so history from earlier runs shows at start.
- `Event.Row` is a Go value and is not stored.
- Tool `search_events` (ReadOnly): input `query` (every word must appear in summary or detail, case-insensitive), `board`, `kind`, `since` (RFC 3339 time), `limit` (default 50, at most 500). Returns events newest first with time, board, row_key, kind, summary, detail.
- A database that cannot be opened is a setup error naming the path.

### Log-tail board (host)

- New `Board.Tail bool`: rows are shown in the order Load gives them (oldest first), the cursor starts on the last row, and after a load the cursor moves to the new last row when it was on the last row before. Scrolling up stops the following; `end` resumes it. The events board sets it and loads oldest first.

### Screen pane keys (host + watcher)

- New optional interface in internal/plugin: `type Typing interface { Typing() bool }`. While a focused screen pane is not typing, the host handles `left/h`, `right/l` (move focus) and `q` (quit) as it does on a table board; while it is typing, the screen gets them.
- `paneScreenHelp` drops "tab next tab / shift+tab previous tab" (the tab bar already shows tab) and adds "←/→ section" when the tab has more than one board and the screen is not typing, matching `help()`.
- Chat screen: the input starts blurred. `enter` focuses it; while focused, `enter` sends and `esc` blurs. Help: not typing, "enter message, ↑/↓ scroll"; typing, "enter send, esc stop typing". Returning nil from Update to pass the focus stays supported for other screens.

## Steps

1. **events-store** (done: fast-forwarded main to 5440d70) from main: SQLite store, `[events]` settings with validation and tests, `search_events` tool, starter config and README. Verify: tests, and a `--once` run with a temporary config and database path.
2. **watcher-chat-keys** (done: fast-forwarded main to d77ec81) from main (parallel with 1; host files model.go and view.go plus plugins/watcher): `Typing`, help line, chat focus. Verify: host tests for focus moving off a non-typing screen pane and not off a typing one, chat tests for enter and esc, help line test.
3. **events-tail** (done: fast-forwarded main to 2265585) after 1 lands: `Board.Tail` in the host, events board uses it. Verify: host tests for following and for not following after scrolling up.

## Risks

- The SQLite driver and cross-compiling: step 1 runs `GOOS=linux GOARCH=arm64 CGO_ENABLED=0 go build -o <scratch path> .` to prove it.
- Two prs processes writing at once: WAL plus busy timeout; a test opens two stores on one file.

## Notes and decisions

- 2026-12-07: Plan written. Approved: 30-day default, q quits from the chat when not typing, land locally with fast-forward instead of pull requests.
- 2026-12-07: Step 2 landed. Esc keeps the draft in the input. While typing, arrows scroll and ←/→ belong to the input, so leaving the chat mid-draft needs esc first.
- 2026-12-07: Step 1 landed. Insert and refresh run in one command rather than tea.Sequence, because the test helpers do not run sequences. A failure to save is shown by the board's next load. SQLite LIKE ignores case only for ASCII letters.
- 2026-12-07: Step 3 landed. A filter change on a tail board with the cursor on the last row also moves it to the new last row. Verified with three events in a scratch database: --once lists them oldest first.
- 2026-12-07: Retention is an integer `keep_days` rather than a duration string, because Go durations have no day unit.
