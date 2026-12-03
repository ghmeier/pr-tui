package ui

import (
	"testing"

	tea "github.com/charmbracelet/bubbletea"
)

func TestWheelStepIsOneNotchUpOrDownOnPress(t *testing.T) {
	up := tea.MouseMsg{Button: tea.MouseButtonWheelUp, Action: tea.MouseActionPress}
	down := tea.MouseMsg{Button: tea.MouseButtonWheelDown, Action: tea.MouseActionPress}

	if WheelStep(up) != -1 || WheelStep(down) != 1 {
		t.Fatalf("up %d, down %d", WheelStep(up), WheelStep(down))
	}
}

func TestWheelStepIgnoresClicksAndWheelReleases(t *testing.T) {
	click := tea.MouseMsg{Button: tea.MouseButtonLeft, Action: tea.MouseActionPress}
	release := tea.MouseMsg{Button: tea.MouseButtonWheelDown, Action: tea.MouseActionRelease}

	if WheelStep(click) != 0 || WheelStep(release) != 0 {
		t.Fatalf("click %d, release %d", WheelStep(click), WheelStep(release))
	}
}

func TestWheelScrollMovesAWholeNotchOfLines(t *testing.T) {
	down := tea.MouseMsg{Button: tea.MouseButtonWheelDown, Action: tea.MouseActionPress}

	if WheelScroll(down) != WheelNotchLines {
		t.Fatalf("scroll = %d", WheelScroll(down))
	}
}
