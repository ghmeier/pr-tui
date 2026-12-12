package ui

import tea "github.com/charmbracelet/bubbletea"

const WheelNotchLines = 3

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

func WheelScroll(event tea.MouseMsg) int {
	return WheelStep(event) * WheelNotchLines
}
