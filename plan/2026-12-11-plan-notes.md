---
title: Show apl notes on the agent plans board
status: completed
tags: [plugins, agent-plans]
created: 2026-12-12
updated: 2026-12-12
---
# Show apl notes on the agent plans board

## Goal

apl 0.11 records notes about a document without editing it (`apl log <doc> -m "…"`). In prs a
person can read those notes in two places:

1. Beside the open document: pressing enter on a plan shows the rendered markdown on the left
   two thirds and that document's notes on the right third, newest first.
2. On the Agent plans tab: a Notes pane beside the board, like Watcher's Suggestions beside its
   Chat, lists the newest notes across every document; enter on a note opens its document.

Reading only. Writing notes stays with `apl log -m`.

## Approach

All of it lives in `plugins/agentplans`. The host already has everything needed: shared tabs
with `Board.Tab` and `Board.Weight`. No configuration changes.

What apl prints (`apl log [doc] --json -n <limit>`, run in the checkout, newest first):

```json
{"entries":[{"hash":"d9c8…","date":"2026-12-11T19:48:16-08:00","author":"Garret Meier",
  "doc":"plan/2026-12-11-try.md","text":"Step one landed in #12"}],"total":2}
```

A new file `notes.go`:

```go
// Note is a note that apl log recorded about a document.
type Note struct {
	// Hash is the commit that holds the note, which stays the same across refreshes.
	Hash    string
	// Doc is the document's file, relative to the checkout's .apl directory.
	Doc     string
	Author  string
	Written time.Time
	Text    string
}

// notesIn runs apl log in the checkout at directory. An empty doc lists the notes of every
// document. It may block, so it runs on a background goroutine.
func notesIn(directory, doc string, limit int) ([]Note, error)
```

Authors are the git names apl prints; they are not resolved to forge logins (apl gives no email).

The version check in `checks.go` gains `minimumNotesVersion = aplVersion{0, 11, 0}` and warns
when apl is older, saying notes are not shown.

### Step 1: notes beside the document

`documentScreen` loads the notes in `Init` alongside the file (`notesIn(row.Checkout,
row.Doc.File, 50)`), delivered as a message keyed by `row.Key()` like `documentLoadedMessage`.

- At a width of 100 columns or more the screen splits: markdown wraps to the left two thirds,
  a dim vertical rule, and the notes on the right third. Narrower, the screen shows only the
  document, as today.
- The panel's header is "Notes". Each note is a dim line `2006-01-02 15:04  Author` in local
  time, its text wrapped below as plain text, and a blank line.
- States: `Loading…`; `No notes yet.`; `Notes failed to load: <first line of the error>`.
- Keys scroll the document as today. The mouse wheel over the panel scrolls the notes with
  their own `ui.Viewport`; selecting and copying with the mouse stays in the document column.

### Step 2: the Notes pane

- The plans board keeps its name `agent_plans` and gets `Tab: "Agent plans"`, `Weight: 2`, and
  the title `Documents`, so the tab reads `Agent plans` and its panes `Documents` and `Notes`.
- A new board `agent_plan_notes`, title `Notes`, `Tab: "Agent plans"`, `Weight: 1`, row noun
  `notes`. Its row is `noteRow{Row; Note}` with the key `repository + "/" + hash`.
- Load: in each checkout, `checkout.docs()` for titles and `notesIn(path, "", 100)`; join the
  notes to their documents to build the `Row` (repository, checkout, path, doc). A note whose
  document is gone keeps its file as the title. All notes sorted newest first, at most 100.
- Columns: `Time` (`01-02 15:04`), `Document` (title, at most 30 wide), `Note` (wrapped).
- Facet: Repositories, as on the plans board.
- Actions: `enter` view opens the note's document in the document screen; `v` opens it in the
  editor.
- `newDocumentScreen` takes the document `Row` explicitly instead of asserting
  `selection.Row.(Row)`, and its help and key handling offer the status key only when
  `selection.ActionLabel(statusKey)` applies, the way the message and watch keys already work.

## Steps

1. Branch `plan-notes-beside-document` (done, pull request 51) from `main`: `notes.go` with its parsing test (replacing
   `shell.Run`), the split document screen with tests for the split and narrow layouts and the
   three panel states, and the version warning. Verify with `go test ./...` and by opening a
   document with notes in a real run.
2. Branch `plan-notes-pane` from step 1 (done, pull request 52): the Notes board, the plans board joining the tab, and
   the document screen opened from a note. Tests: notes from two documents load newest first
   with their titles, and enter on a note opens its document. Verify with `--once`.

## Risks

- Layout of the split screen and the mouse handling across two columns is the least certain
  part, so it goes first.
- Older apl fails on `apl log --json`. The panel and pane show the failure as text or a load
  error, and the check explains the fix.
- `--once` now prints a Notes board too; that is expected.

## Notes and decisions

- 2026-12-11: The user chose both placements and reading only.
- 2026-12-11: Step 1 landed in pull request 51. The note type is unexported because only this package uses it. The panel rule is "│ " so notes do not touch it. Left alone: the strings.Split(ansi.Wrap(...)) wrapper also appears in internal/plugin/table.go, plugins/watcher/chatscreen.go, and plugins/pullrequests/comments.go and could move into internal/ui.
- 2026-12-11: Step 2 landed in pull request 52. The notes board is named agent_plans_notes (pluginName + "_notes"). The note field is File, not Doc, because noteRow embeds both Row and note. Same-second notes keep apl's order through a stable sort. The Note column wraps; multi-line notes are joined to one line first. The document screen offers status, message, and watch keys only when the opening board has them.
