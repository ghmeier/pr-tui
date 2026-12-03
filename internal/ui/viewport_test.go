package ui

import (
	"slices"
	"testing"
)

func numberedLines(count int) []string {
	lines := make([]string, count)
	for index := range lines {
		lines[index] = string(rune('a' + index%26))
	}
	return lines
}

func TestViewportScrollPagesDownThenReachesTheEndAndHome(t *testing.T) {
	const lineCount, rows = 100, 10
	var viewport Viewport

	viewport.Scroll("pgdown", lineCount, rows)
	pagedDown := viewport.Offset
	viewport.Scroll("end", lineCount, rows)
	atEnd := viewport.Offset
	viewport.Scroll("home", lineCount, rows)

	if pagedDown != rows || atEnd != lineCount-rows || viewport.Offset != 0 {
		t.Fatalf("after a page %d, at the end %d, at home %d", pagedDown, atEnd, viewport.Offset)
	}
}

func TestViewportScrollReportsWhetherTheKeyWasAScrollingKey(t *testing.T) {
	var viewport Viewport

	if !viewport.Scroll(" ", 50, 5) || viewport.Scroll("x", 50, 5) {
		t.Fatal("space should scroll and x should not")
	}
}

func TestViewportClampKeepsTextShorterThanTheRowsAtTheTop(t *testing.T) {
	viewport := Viewport{Offset: 7}

	viewport.Clamp(3, 10)

	if viewport.Offset != 0 {
		t.Fatalf("offset = %d", viewport.Offset)
	}
}

func TestViewportClampKeepsTheOffsetWithinTheLastPage(t *testing.T) {
	viewport := Viewport{Offset: 500}

	viewport.Clamp(100, 10)

	if viewport.Offset != 90 {
		t.Fatalf("offset = %d", viewport.Offset)
	}
}

func TestViewportVisibleIsTheRowsFromTheOffset(t *testing.T) {
	lines := numberedLines(20)
	viewport := Viewport{Offset: 4}

	visible := viewport.Visible(lines, 5)

	if !slices.Equal(visible, lines[4:9]) {
		t.Fatalf("visible = %q", visible)
	}
}

func TestViewportPositionSaysWhichLinesShowWhenTheTextIsTallerThanTheRows(t *testing.T) {
	viewport := Viewport{Offset: 30}

	if position := viewport.Position(120, 30); position != "lines 31–60 of 120" {
		t.Fatalf("position = %q", position)
	}
}

func TestViewportPositionIsEmptyWhenAllTheLinesFit(t *testing.T) {
	var viewport Viewport

	if position := viewport.Position(10, 30); position != "" {
		t.Fatalf("position = %q", position)
	}
}
