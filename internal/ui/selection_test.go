package ui

import (
	"testing"
	"time"

	tea "github.com/charmbracelet/bubbletea"
)

// replaceClock makes Now the returned time, which a test moves forward, until the test ends.
func replaceClock(t *testing.T) *time.Time {
	t.Helper()
	current := time.Date(2026, 1, 2, 3, 4, 5, 0, time.UTC)
	original := Now
	Now = func() time.Time { return current }
	t.Cleanup(func() { Now = original })
	return &current
}

func TestSecondPressOnTheSameSpotWithinTheIntervalIsADoubleClick(t *testing.T) {
	clock := replaceClock(t)
	var clicks Clicks

	first := clicks.Press(3)
	*clock = clock.Add(DoubleClickInterval)
	second := clicks.Press(3)

	if first || !second {
		t.Fatalf("first = %v, second = %v", first, second)
	}
}

func TestSecondPressOnAnotherSpotIsNotADoubleClick(t *testing.T) {
	replaceClock(t)
	var clicks Clicks

	clicks.Press(3)

	if clicks.Press(4) {
		t.Fatal("a press on another spot was a double click")
	}
}

func TestSecondPressAfterTheIntervalIsNotADoubleClick(t *testing.T) {
	clock := replaceClock(t)
	var clicks Clicks

	clicks.Press(3)
	*clock = clock.Add(DoubleClickInterval + time.Millisecond)

	if clicks.Press(3) {
		t.Fatal("a slow press was a double click")
	}
}

func TestThirdPressIsNotAnotherDoubleClick(t *testing.T) {
	replaceClock(t)
	var clicks Clicks

	clicks.Press(3)
	clicks.Press(3)

	if clicks.Press(3) {
		t.Fatal("the third press was a double click")
	}
}

func TestReleaseAfterLeavingThePressedLineReportsADragAndKeepsTheSelection(t *testing.T) {
	var selection LineSelection
	selection.Press(4)
	selection.DragTo(6)

	dragged := selection.Release()

	if !dragged || !selection.Covers(5) {
		t.Fatalf("dragged = %v, covers 5 = %v", dragged, selection.Covers(5))
	}
}

func TestReleaseOnThePressedLineIsAClickThatSelectsNothing(t *testing.T) {
	var selection LineSelection
	selection.Press(4)

	clicked := selection.Release()

	if clicked || selection.Covers(4) {
		t.Fatalf("clicked = %v, covers 4 = %v", clicked, selection.Covers(4))
	}
}

func TestSelectedTextStripsStylesTrailingSpacesAndSharedIndentation(t *testing.T) {
	lines := []string{"    " + BoldStyle.Render("first") + "   ", "", "      second  "}

	text := SelectedText(lines)

	if expected := "first\n\n  second"; text != expected {
		t.Fatalf("text = %q, expected %q", text, expected)
	}
}

func TestLineMouseCopiesTheDraggedLinesOnRelease(t *testing.T) {
	var mouse LineMouse
	body := Body{Top: 1, Rows: 5}
	press := tea.MouseMsg{Y: 2, Button: tea.MouseButtonLeft, Action: tea.MouseActionPress}
	motion := tea.MouseMsg{Y: 4, Button: tea.MouseButtonLeft, Action: tea.MouseActionMotion}
	release := tea.MouseMsg{Y: 4, Button: tea.MouseButtonLeft, Action: tea.MouseActionRelease}

	lines := []string{"zero", "one", "two", "three", "four", "five"}

	mouse.Handle(press, body, lines)
	mouse.Handle(motion, body, lines)
	text, copy := mouse.Handle(release, body, lines)

	if expected := SelectedText(lines[1:4]); !copy || text != expected {
		t.Fatalf("text = %q, copy = %v, expected %q", text, copy, expected)
	}
}

func TestSelectedTextReplacesTheCursorMarkerWithASpaceSoIndentationStaysAligned(t *testing.T) {
	lines := []string{CursorMarker + " selected", "  other"}

	text := SelectedText(lines)

	if expected := "selected\nother"; text != expected {
		t.Fatalf("text = %q, expected %q", text, expected)
	}
}

func TestLineMouseCopiesUpToTheLastLineWhenTheLinesGotShorterDuringTheDrag(t *testing.T) {
	var mouse LineMouse
	body := Body{Top: 0, Rows: 10}
	press := tea.MouseMsg{Y: 1, Button: tea.MouseButtonLeft, Action: tea.MouseActionPress}
	motion := tea.MouseMsg{Y: 4, Button: tea.MouseButtonLeft, Action: tea.MouseActionMotion}
	release := tea.MouseMsg{Y: 4, Button: tea.MouseButtonLeft, Action: tea.MouseActionRelease}
	lines := []string{"zero", "one", "two", "three", "four"}

	mouse.Handle(press, body, lines)
	mouse.Handle(motion, body, lines)
	text, copy := mouse.Handle(release, body, lines[:3])

	if expected := SelectedText(lines[1:3]); !copy || text != expected {
		t.Fatalf("text = %q, copy = %v, expected %q", text, copy, expected)
	}
}

func TestDoubleClickCopiesTheLineUnderTheFirstPressWhenTheLinesMoveBetweenPresses(t *testing.T) {
	replaceClock(t)
	var mouse LineMouse
	body := Body{Top: 0, Rows: 10}
	press := tea.MouseMsg{Y: 2, Button: tea.MouseButtonLeft, Action: tea.MouseActionPress}
	before := []string{"zero", "one", "two"}
	after := []string{"two", "one", "zero"}

	mouse.Handle(press, body, before)
	text, copy := mouse.Handle(press, body, after)

	if !copy || text != before[2] {
		t.Fatalf("text = %q, copy = %v, expected %q", text, copy, before[2])
	}
}
