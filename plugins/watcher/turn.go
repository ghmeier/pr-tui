package watcher

import (
	"time"

	"github.com/ghmeier/pr-tui/internal/ui"
)

type turn struct {
	sequence int
	started  time.Time
	messages []string
	reply    string
	toolUses []ToolUse
	failure  string
}

func (finished turn) summary() string {
	if finished.failure != "" {
		return "Failed: " + ui.FirstLineOfText(finished.failure)
	}
	if summary := ui.FirstLineOfText(finished.reply); summary != "" {
		return summary
	}
	return "no reply"
}
