package ui

import (
	"testing"
	"time"

	tea "github.com/charmbracelet/bubbletea"
)

func replaceClock(t *testing.T) *time.Time {
	t.Helper()
	current := time.Date(2026, 1, 2, 3, 4, 5, 0, time.UTC)
	original := Now
	Now = func() time.Time { return current }
	t.Cleanup(func() { Now = original })
	return &current
}

func TestSecondPressIsADoubleClickOnlyOnTheSameSpotWithinTheInterval(t *testing.T) {
	cases := map[string]struct {
		secondSpot int
		delay      time.Duration
		expected   bool
	}{
		"the same spot within the interval": {3, DoubleClickInterval, true},
		"another spot":                      {4, 0, false},
		"the same spot after the interval":  {3, DoubleClickInterval + time.Millisecond, false},
	}

	for description, example := range cases {
		t.Run(description, func(t *testing.T) {
			clock := replaceClock(t)
			var clicks Clicks

			first := clicks.Press(3)
			later := clock.Add(example.delay)
			Now = func() time.Time { return later }
			second := clicks.Press(example.secondSpot)

			if first || second != example.expected {
				t.Fatalf("first = %v, second = %v, expected second %v", first, second, example.expected)
			}
		})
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

func TestSelectedTextStripsStylesTrailingSpacesCursorMarkersAndSharedIndentation(t *testing.T) {
	cases := map[string]struct {
		lines    []string
		expected string
	}{
		"styles, trailing spaces, and shared indentation": {
			[]string{"    " + BoldStyle.Render("first") + "   ", "", "      second  "},
			"first\n\n  second",
		},
		"a cursor marker, which keeps the indentation aligned": {
			[]string{CursorMarker + " selected", "  other"},
			"selected\nother",
		},
	}

	for description, example := range cases {
		t.Run(description, func(t *testing.T) {
			text := SelectedText(example.lines)

			if text != example.expected {
				t.Fatalf("text = %q, expected %q", text, example.expected)
			}
		})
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
