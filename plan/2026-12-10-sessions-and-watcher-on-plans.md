---
title: Sessions and watcher on plans
status: completed
tags: [agent-sessions, watcher, agent-plans]
created: 2026-12-10
updated: 2026-12-10
next_step: Merge #48, then #49 (point it at main first), then tag a patch release
---
# Sessions and watcher on plans

## Goal

On the agent plans board, a document that a live agent session mentions shows 🤖 next to its
status, `c` messages that session, and `C` messages the watcher about the document. Both keys also
work while reading the document. The watcher can read the document through a read-only tool.

Continues step 3 of [the sessions plan](2026-11-25-message-claude-sessions.md), which was never
built. The session scan already collects the apl documents each session mentions
(`Session.Documents`).

## Approach

- **Matching.** A session works on a document when `Session.Documents` contains `row.Doc.File`
  and `Session.Repository == row.Repository`.
- **Shared text.** `agentplans.Row.MessagePrefill()`, next to the row type, as
  `PullRequest.MessagePrefill()` is for pull requests:
  `About plan: <title>`, `File: .apl/<file>`, `Repository: <name>`, `Status: <status>`, then a
  blank line. It says "research" or "handoff" for those types instead of "plan".
- **Agent sessions plugin**, when `host.Enabled(agentplans.BoardName)`: the session column drawn
  within the plans board's Status column (🤖), and the `c` "message session" action, reusing
  `sessionColumn` and `messageAction` with a plans matcher and prefill. `list_sessions` reports each
  session's `documents` too, so the watcher can find a plan's session.
- **Watcher plugin**, when `host.Enabled(agentplans.BoardName)`: `C` "message watcher" on the plans
  board, the same editor flow as on the pull request board with the plan prefill.
- **Agent plans plugin**: a read-only tool `read_document`, input `repository` and `file` as the
  board shows them. It finds the row among the board's loaded rows (so only listed documents can be
  read) and returns the front matter fields and the text, reading the file in the result's
  Command. The watcher's fixed instructions gain one sentence saying a message may be about an apl
  document, which it reads with `read_document`.
- **Host.** `Selection.ActionLabel(key string) (label string, applies bool)`: the label of the
  board's keyed action with that key that applies to the row as the board has it now. The document
  screen forwards `c` and `C` with `RunAction` and lists them in its help line only when
  `ActionLabel` says they apply, so it shows nothing for a plugin that is off.
- No new configuration.

## Steps

1. **Sessions on the plans board** (done: pull request #48, branch `agent-sessions-plans`, from `main`).
   `Row.MessagePrefill`, the 🤖 mark, `c`, `documents` in `list_sessions`, `Selection.ActionLabel`,
   and the document screen forwarding `c` and `C`. Tests: a session mentioning the document in the
   same repository marks it and one in another repository does not; `c` sends the edited text to
   the matched session; the screen's help lists `c` only when it applies; an `ActionLabel` host
   test. Verify with `make test` and `--once` against the real checkouts (🤖 on a plan an open
   session mentions).
2. **Watcher on the plans board** (done: pull request #49, branch `watcher-plans`, from step 1). `C` on the plans board and
   `read_document` with the instruction line. Tests: `C` queues the edited plan message;
   `read_document` returns a listed document's text and refuses one the board does not list. Verify
   with `make test` and `--once`.

## Risks

- Transcripts mention plan paths more loosely than pull request URLs, so a session that only read a
  plan once also matches. Same heuristic as the pull request board; checked in step 1 against real
  sessions.

## Notes and decisions

- 2026-12-10: The user chose a `read_document` tool for the watcher and `c`/`C` on the document
  screen as well as the board.
- 2026-12-10: Step 1 is pull request #48. Against real sessions one of 220 documents is marked, a
  gazebo plan a live gazebo session has open. A selection now carries all the board's actions, for
  `Selection.ActionLabel`.
- 2026-12-10: Step 2 is pull request #49, stacked on #48. `agentplanstest` holds the stub plans
  provider for other packages' tests. The watcher test reaches the plans board by tab position,
  because the host has no way to select a board by name in tests.
