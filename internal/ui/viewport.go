package ui

import "fmt"

// Viewport is the first line shown of text taller than the rows it is shown in.
type Viewport struct{ Offset int }

// Scroll handles up, down, pgup, pgdown, b, space, home, and end, and reports whether the key was
// one of them. It can leave the offset outside the text, which Clamp corrects.
func (viewport *Viewport) Scroll(key string, lineCount, rows int) bool {
	switch key {
	case "up":
		viewport.Offset--
	case "down":
		viewport.Offset++
	case "pgup", "b":
		viewport.Offset -= rows
	case "pgdown", " ":
		viewport.Offset += rows
	case "home":
		viewport.Offset = 0
	case "end":
		viewport.Offset = lineCount - rows
	default:
		return false
	}
	return true
}

// Clamp keeps the offset within the text.
func (viewport *Viewport) Clamp(lineCount, rows int) {
	viewport.Offset = max(0, min(viewport.Offset, lineCount-rows))
}

// Visible is the lines shown, after clamping.
func (viewport *Viewport) Visible(lines []string, rows int) []string {
	viewport.Clamp(len(lines), rows)
	return lines[viewport.Offset:min(len(lines), viewport.Offset+rows)]
}

// Position says which lines show, as in "lines 1–30 of 120", for a screen's status line. It is
// empty when all the lines fit.
func (viewport Viewport) Position(lineCount, rows int) string {
	if lineCount <= rows {
		return ""
	}
	viewport.Clamp(lineCount, rows)
	return fmt.Sprintf("lines %d–%d of %d", viewport.Offset+1, viewport.Offset+rows, lineCount)
}
