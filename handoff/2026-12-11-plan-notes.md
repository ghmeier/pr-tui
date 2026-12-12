---
title: apl notes on the agent plans board
status: open
tags: [plugins, agent-plans]
branch: main
created: 2026-12-12
updated: 2026-12-12
---
# apl notes on the agent plans board

## Context

apl 0.11 records notes about a document without editing it (`apl log <doc> -m "…"`). prs now
shows them, read only. Plan: [plan/2026-12-11-plan-notes.md](../plan/2026-12-11-plan-notes.md).

## Done

- Pull request 51: the document screen splits at 100 columns or more, with the markdown on
  the left two thirds and the document's 50 newest notes on the right. The mouse wheel over the
  panel scrolls the notes; selection stays in the document column. The apl check warns below
  0.11.0.
- Pull request 52: the Agent plans tab has two panes, Documents (the `agent_plans` board,
  renamed from "Agent plans") and Notes (`agent_plans_notes`), the 100 newest notes across every
  checkout. Enter opens the note's document; `v` opens its file.

Key files in `plugins/agentplans`: `notes.go` (`note`, `notesIn`), `noteboard.go`,
`documentscreen.go` (`splitWidths`, `noteLines`, `handleMouse`), `checks.go`.

## In progress

Nothing.

## Next steps

- Writing a note from prs (a key that prompts and runs `apl log <doc> -m`) was left out by
  choice; add it if wanted.
- The `read_document` agent tool could return the document's notes too.
- The `strings.Split(ansi.Wrap(...), "\n")` wrapper appears in four packages and could move into
  `internal/ui`.
- No release has been tagged for this work.

## Gotchas

- `notesIn` with an empty doc lists every document's notes; the Notes board runs its own
  `apl ls` per checkout for titles, so tests that count apl calls see one more per checkout,
  and the two boards load concurrently, so call order is not fixed.
- apl lists notes newest first, but notes written in the same second share a timestamp; the
  Notes board's sort is stable so they keep apl's order.
- Note authors are the git names apl prints. apl gives no email, so they are not resolved to
  forge logins like document authors are.
- The document screen takes its document `Row` explicitly, because a note row's selection is
  not a document row. Keys that other plugins add (status, message, watch) are offered only when
  `selection.ActionLabel` says the opening board has them.
