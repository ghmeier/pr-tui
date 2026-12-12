package ui

import (
	"testing"

	tea "github.com/charmbracelet/bubbletea"
)

func TestWheelStepIsOneNotchUpOrDownOnPressAndNothingForOtherEvents(t *testing.T) {
	up := tea.MouseMsg{Button: tea.MouseButtonWheelUp, Action: tea.MouseActionPress}
	down := tea.MouseMsg{Button: tea.MouseButtonWheelDown, Action: tea.MouseActionPress}

	click := tea.MouseMsg{Button: tea.MouseButtonLeft, Action: tea.MouseActionPress}
	release := tea.MouseMsg{Button: tea.MouseButtonWheelDown, Action: tea.MouseActionRelease}

	if WheelStep(up) != -1 || WheelStep(down) != 1 || WheelStep(click) != 0 || WheelStep(release) != 0 {
		t.Fatalf("up %d, down %d, click %d, release %d", WheelStep(up), WheelStep(down), WheelStep(click), WheelStep(release))
	}
}
