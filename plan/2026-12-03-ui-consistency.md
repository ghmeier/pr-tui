---
title: Consistent screen frame, scrolling, and copy
status: completed
next_step: Done; all three steps landed on main (not pushed).
tags: [ui, host]
created: 2026-12-03
updated: 2026-12-03
---
# Consistent screen frame, scrolling, and copy

## Goal

Every view looks and behaves the same way at its edges:

- Every screen has one header line, its body, then the same two bottom lines as a board: a status line and a help line. The status line shows a question, a choice, or a notice, and otherwise a dim position such as "file 2 of 5" or "lines 1–30 of 120". The help line ends in "esc back".
- Selecting text works the same everywhere. Dragging over lines highlights them and copies them when the button is released, in the diff, description, document, and run screens. A double click copies what is under the pointer: a cell on a board, a line on a screen.
- The mouse wheel moves a cursor one item where there is a cursor (board, diff, run screen), and scrolls text three lines where there is none (description, document).
- Paging keys are the same in every scrolling screen: pgup/pgdn and b/space.

The code gets shorter: screens stop padding, truncating, drawing notices, and appending "esc back" themselves, and the description and document screens share one scrolling helper.

No configuration changes.

## Research summary

- Screens draw their own notice and help lines. The host draws a third line under them when the board has a notice or a question (`internal/plugin/view.go` `viewTopScreen`), so a copy notice in the diff screen appears below its help line, and two notices can show at once.
- Notice lifetimes differ: the diff screen clears its notice on any key, the run screen on reload, the description and document screens never, and the board on the next load.
- Only the board (double click on a cell) and the diff screen (drag) can copy. The program captures the mouse (`tea.WithMouseCellMotion`), so the terminal's own selection is unavailable everywhere.
- Wheel: the board and diff move one row with their own button checks, the description and document screens use `ui.WheelScroll` (three lines), and the run and form screens ignore it.
- Duplicated per screen: the `height-3` row arithmetic, padding to height, `ansi.Truncate(…, "…")` on each line, the notice line, `"esc", "back"`, the offset clamp and paging keys (description and document are near copies), and the wheel check.
- While a question or choice is pending over a screen, keys go to the answer but the mouse still reaches the screen.
- Menu help says "↑↓" and every other help line says "↑/↓".

## Approach

### 1. The host draws a screen's frame (`internal/plugin`)

The `Screen` interface gains two methods:

```go
type Screen interface {
	Init() tea.Cmd
	// Update returns a nil Screen to close itself.
	Update(message tea.Msg) (Screen, tea.Cmd)
	// View draws the header and body in at most height lines. The host truncates each line to
	// the width, pads to the height, and draws the status and help lines below.
	View(width, height int) string
	// Help is the screen's keys and labels, in pairs, for the help line. The host adds "esc back".
	Help() []string
	// Status is a short description of where the screen is, such as "file 2 of 5", shown dim on
	// the status line when nothing else is.
	Status() string
}
```

- `viewTopScreen` always gives the screen `height-2` lines (or less the menu, as now), truncates and pads its output, then draws `statusLine` and the help line, exactly like the board view. The status line's priority: menu, choice, question, board notice, then the screen's `Status()` in dim. The help line is `ui.HelpLine(append(screen.Help(), "esc", "back")...)`, and is empty while a question or choice is pending, as on a board.
- Screens drop their `notice` fields. A screen shows a notice with `selection.Run(plugin.Effect{Notice: …})`, so every notice is the board's notice and appears in one place.
- **Notice lifetime:** a key press clears the notice of the board it reaches (the focused board, or the board of the top screen) unless a command is still running on it. A load no longer needs to be what clears it, but it still may.
- While a question, choice, or menu is pending over a screen, mouse events are dropped, as they are on a board.
- Every screen draws one header line: a bold label, two spaces, the title, then dim details. The run screen folds its three lines into one ("owner/repo  Workflow  ✓ success · 3m  Title"); the form keeps its title line and the blank line below it.
- Menu and filter help say "↑/↓" like the rest.

### 2. Shared scrolling (`internal/ui`)

```go
// Viewport is the first line shown of text taller than the rows it is shown in.
type Viewport struct{ Offset int }

// Scroll handles up, down, pgup, pgdown, b, space, home, and end, and reports whether the key was one of them.
func (viewport *Viewport) Scroll(key string, rows int) bool
// Clamp keeps the offset within the text.
func (viewport *Viewport) Clamp(lineCount, rows int)
// Visible is the lines shown, after clamping.
func (viewport *Viewport) Visible(lines []string, rows int) []string
// Position says which lines show, as in "lines 1–30 of 120", for a screen's Status.
func (viewport Viewport) Position(lineCount, rows int) string
```

- The description and document screens use it. The document screen still maps j and k to up and down; the description screen keeps j and k for its entries.
- `ui.WheelStep(event) int` returns −1, 0, or 1, and `WheelScroll` becomes `WheelStep(event) * WheelNotchLines`. The board and the diff screen use `WheelStep` instead of their own button checks. The run screen gains the wheel, which moves its job cursor.
- The diff screen accepts b and space for paging. Every help line says "pgup/pgdn page".
- Status lines: diff "file N of M", description and document `Viewport.Position`, run "job N of M", form "field N of M".

### 3. Select to copy everywhere (`internal/ui`)

```go
// LineSelection is the lines of a screen's body that the pointer was pressed on and dragged over.
type LineSelection struct {
	Anchor, End int
	Held        bool
}
func (selection LineSelection) Covers(line int) bool
```

plus a press, drag, and release helper that turns mouse events and the body's first line into one of: nothing, drag in progress, copy these lines, or double click on this line. The double click interval moves to `ui` so the board and screens share it. Highlighting uses one helper (`ui.Highlight(line, width)`, the reverse-video rendering `highlightSelected` does today).

- The diff screen keeps its side-of-split and code-only extraction on top of the shared state.
- The description, document, and run screens copy the plain text (`ansi.Strip`, trailing spaces trimmed) of the selected lines through `Effect{Copy}`.
- A double click on a screen line copies that line, matching a double click on a board cell.
- Board rows are not drag-selectable; a board keeps its double click.

## Steps

Each step is one branch from `main`, in order, because they all touch the same screens.

1. **`screen-frame`** (done, landed on main as 47f6ecb and deb0f36): section 1. All five screens implement `Help` and `Status`, lose their notice lines, padding, truncation, and "esc back". Notice lifetime and mouse gating in the host. Host tests in `internal/plugin` with a fake screen: status and help lines are drawn below a screen; a notice replaces the status; a key clears the notice; the mouse does not reach a screen while asking. Verify with `go vet`, `gofmt`, `go test ./...`, and `--once`.
2. **`shared-scrolling`** (done, landed on main as 62c2da3, 702ce87, 48b3df2): section 2. `ui.Viewport` and `ui.WheelStep` with their own tests; screen tests keep passing with the old assertions for scrolling, plus the run screen wheel and diff b/space.
3. **`select-to-copy`** (done, landed on main as 6136fdf through 7972ff3): section 3. Shared selection helper tests in `internal/ui`; one drag-copy test per screen that gains it, the existing diff selection tests unchanged in behavior.

## Risks

- Changing the `Screen` interface touches every screen and many tests that assert on screen views. Step 1 goes first because it is the widest change and the others build on its frame.
- Moving screen notices to the board means a notice arrives one message later (through a command). Tests that read the view straight after `Update` must run the returned command; `plugintest` already does this for effects.
- Clearing notices on a key may hide a failure the user did not read; a running command keeps "Working…" in place.

## Notes and decisions

- 2026-12-03: Research by three agents (info bars, mouse and copy, duplication). `shell.WriteClipboard` always returns nil because OSC 52 cannot report failure; left alone.
- 2026-12-03: The user approved the plan and chose to land each branch locally (fast-forward main) instead of opening pull requests. Copy: drag on every screen, plus a double click that copies a board cell or a screen line. The user suggested shift+click for single copy; it was dropped because kitty, Ghostty, iTerm2, and WezTerm keep shift+click for their own selection while an app has the mouse. Board rows are not drag-selectable. Notices clear on the next key press.
- 2026-12-03: screen-frame landed. Beyond the brief: a key press keeps "Writing in your editor…" (that command is not counted as running) and does not clear a notice while a question or choice waits. Notices that screens send themselves, such as "Posting comment…", are not counted commands, so a key clears them. The run screen header is one line. Failed loads in the document and run screens show a dim placeholder body. `updateDescription` puts its failure notice first in a `tea.BatchMsg` to let an open screen's more specific notice win, but the commands in a batch run concurrently, so the order is not guaranteed; the comment claiming it is gets corrected in step 2.
- 2026-12-03: shared-scrolling landed. `Viewport.Scroll` takes the line count so `end` needs no sentinel. The diff screen now pages with b and space; an earlier test pinned them as no-ops with no recorded reason, and it was replaced. Bubble Tea v1.3.10 runs a batch's commands concurrently (`execBatchMsg`), so the description save's failure notice and an open screen's notice can arrive in either order; the comment that said otherwise is gone.
- 2026-12-03: select-to-copy landed. Beyond the brief: `ui.Body`, `ui.HeaderLines`, `ui.LineMouse` (with `HandleScrolled` for viewport screens), and plugintest `Click`, `Drag`, `ReplaceClipboard`, `FreezeClock`. The code review found that a double click on a run screen job other than the cursor job copied nothing or the wrong line, because the first press re-lays out the lines. Double clicks are now keyed by terminal row and copy the text under the first press. A press that moves the run screen's cursor starts no selection. `SelectedText` turns a leading cursor marker into a space.
- 2026-12-03: Left alone: the form's escape label is now the host's "esc back" although escape discards the form; notices a screen sends itself ("Posting comment…", "Updating description…") are not counted as running, so any key clears them while the post is in flight; `shell.WriteClipboard` cannot report an OSC 52 failure.
