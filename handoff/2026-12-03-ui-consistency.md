---
title: Consistent screen frame, scrolling, and copy
status: closed
tags: []
branch: main
created: 2026-12-03
updated: 2026-12-03
---
# Consistent screen frame, scrolling, and copy

Plan: [plan/2026-12-03-ui-consistency](../plan/2026-12-03-ui-consistency.md)

## What was built

All of it is on local `main` (48b3df2 and 7972ff3 are the step ends) and has not been pushed.

- **Screen frame.** `Screen` gained `Help() []string` and `Status() string`. `viewTopScreen` in `internal/plugin/view.go` gives a screen `height-2` lines, then truncates and pads them with `fitLines`. It draws the same status and help lines as a board through `bottomLines` and `urgentStatus`. Screens keep no notice field; they send `selection.Run(plugin.Effect{Notice: …})`. `dismissNotice` in `model.go` clears the notice of the board a key reaches, unless a command is running on it, a question is pending, or the notice is "Writing in your editor…".
- **Scrolling.** `ui.Viewport` (`internal/ui/viewport.go`) is used by the description and document screens, and its `Position` is their `Status`. `ui.WheelStep` replaces the hand-written wheel checks. The run screen moves its cursor with the wheel. The diff screen pages with b and space too.
- **Copying.** `internal/ui/selection.go` holds `Clicks` (double click by spot, clock `ui.Now`), `LineSelection`, `LineMouse` (press, drag, and release handling for screens that copy plain lines), `Highlight`, and `SelectedText`. The board's cell double click uses `Clicks`. The diff screen keeps its own side-aware handling on top of `LineSelection` and `Clicks`.

## Gotchas

- Bubble Tea v1.3.10 runs the commands of a `tea.BatchMsg` concurrently, so their messages can arrive in either order.
- `LineMouse` recognises a double click by terminal row and copies the text under the first press. The run screen re-lays out its lines when a press moves the cursor, so a line index would not stay put.
- Testing the mouse through tmux: send each SGR mouse sequence as one `tmux send-keys -H` call, with the escape byte included. Sending the escape byte on its own reads as an Escape key press and closes the screen.
- Use `plugintest.ReplaceClipboard` and `plugintest.FreezeClock` in tests. Copies go through `Effect{Copy}`.

## Next steps

- Optional: let a screen override the host's "esc back" label (the form discards its input on escape).
- Optional: run comment and description posts through `Effect.Command` so their "Posting…" notices count as running and survive a key press.
