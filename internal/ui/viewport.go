package ui

import "fmt"

type Viewport struct{ Offset int }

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

func (viewport *Viewport) Clamp(lineCount, rows int) {
	viewport.Offset = max(0, min(viewport.Offset, lineCount-rows))
}

func (viewport *Viewport) Visible(lines []string, rows int) []string {
	viewport.Clamp(len(lines), rows)
	return lines[viewport.Offset:min(len(lines), viewport.Offset+rows)]
}

func (viewport Viewport) Position(lineCount, rows int) string {
	if lineCount <= rows {
		return ""
	}
	viewport.Clamp(lineCount, rows)
	return fmt.Sprintf("lines %d–%d of %d", viewport.Offset+1, viewport.Offset+rows, lineCount)
}
