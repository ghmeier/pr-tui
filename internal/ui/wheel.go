package ui

import tea "github.com/charmbracelet/bubbletea"

// WheelNotchLines is how many lines of a scrolling view one notch of the mouse wheel moves.
const WheelNotchLines = 3

// WheelStep is the direction a mouse event moves a view by: -1 for a wheel-up press, 1 for a
// wheel-down press, and 0 for anything else.
func WheelStep(event tea.MouseMsg) int {
	if event.Action != tea.MouseActionPress {
		return 0
	}
	switch event.Button {
	case tea.MouseButtonWheelUp:
		return -1
	case tea.MouseButtonWheelDown:
		return 1
	}
	return 0
}

// WheelScroll is the number of lines a mouse event scrolls a view by: negative for up, positive
// for down, and zero for anything that is not a wheel notch.
func WheelScroll(event tea.MouseMsg) int {
	return WheelStep(event) * WheelNotchLines
}
