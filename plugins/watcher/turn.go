package watcher

import (
	"time"

	"github.com/ghmeier/pr-tui/internal/ui"
)

// turn is one finished turn: what the person said to start it, and what came back.
type turn struct {
	sequence int
	started  time.Time
	// messages are what the person said to start the turn, in order.
	messages []string
	reply    string
	// toolUses are the tools the agent called, in order.
	toolUses []ToolUse
	// failure is the error of a turn that failed, and empty for one that did not.
	failure string
}

// summary is the one line the board shows for the turn.
func (finished turn) summary() string {
	if finished.failure != "" {
		return "Failed: " + ui.FirstLineOfText(finished.failure)
	}
	if summary := ui.FirstLineOfText(finished.reply); summary != "" {
		return summary
	}
	return "no reply"
}
