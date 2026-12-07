---
title: Event history on disk, log-tail events board, watcher chat keys
type: handoff
status: closed
created: 2026-12-07
updated: 2026-12-07
---

# Event history on disk, log-tail events board, watcher chat keys

Continues [the plan](../plan/2026-12-07-event-history-and-watcher-keys.md). All three steps were fast-forwarded onto local main (085f486..2265585). Not pushed or released.

## What was built

- **Event store:** plugins/events/store.go keeps events in SQLite through modernc.org/sqlite (pure Go, because releases build with CGO_ENABLED=0). WAL and a 5-second busy timeout let two prs processes share the file. `[events] database` (default `$XDG_STATE_HOME/prs/events.db` or `~/.local/state/prs/events.db`) and `keep_days` (default 30, 0 keeps everything; pruned at setup).
- **search_events tool:** plugins/events/tools.go. Read-only; query words must all appear in summary or detail (LIKE, ASCII case-insensitive), plus board, kind, since (RFC 3339), limit (default 50, at most 500). Newest first.
- **Board.Tail:** internal/plugin/board.go `applyFilters`. Rows oldest first; the cursor follows the last row while it is on it. The events board uses it.
- **plugin.Typing:** a screen pane that is not typing lets the host handle left/right/h/l and q. The pane help line no longer repeats the tab keys. The watcher chat starts blurred: enter types, esc stops typing and keeps the draft.

## Gotchas

- The subscriber inserts and refreshes in one command, not tea.Sequence, because plugintest's settle helpers do not run sequences.
- A failure to save events is held and shown by the board's next load, once.
- Event.Row is not stored; search results have only the text fields.
- The binary grew by the modernc.org/sqlite dependencies.

## Next steps

- Push main and tag a release when ready.
- Worktrees prs.events-store, prs.watcher-chat-keys, and prs.events-tail are merged and can be removed with `wt remove`.
