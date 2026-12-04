package watcher

import (
	"fmt"
	"slices"
	"strings"
	"time"

	"github.com/ghmeier/pr-tui/internal/plugin"
)

// userKind is what a turn started by the person's message says woke it.
const userKind = "you"

// shownKinds is how many kinds the Woken by cell names before it counts the rest.
const shownKinds = 3

// turn is one finished turn: what woke it, what it was told, and what came back.
type turn struct {
	sequence int
	started  time.Time
	wokenBy  string
	// messages are what the person said to start the turn, in order.
	messages []string
	prompt   string
	reply    string
	// toolUses are the tools the agent called, in order.
	toolUses []ToolUse
	// failure is the error of a turn that failed, and empty for one that did not.
	failure string
}

// summary is the one line the board shows for the turn.
func (finished turn) summary() string {
	if finished.failure != "" {
		return "Failed: " + firstLine(finished.failure)
	}
	if summary := firstLine(finished.reply); summary != "" {
		return summary
	}
	return "no reply"
}

// wokenBy names what started a turn: the person, then the distinct kinds of event in the order they
// arrived, with the number left out when there are many.
func wokenBy(events []plugin.Event, messages []string) string {
	var kinds []string
	if len(messages) > 0 {
		kinds = append(kinds, userKind)
	}
	for _, event := range events {
		if !slices.Contains(kinds, event.Kind) {
			kinds = append(kinds, event.Kind)
		}
	}
	if len(kinds) <= shownKinds {
		return strings.Join(kinds, ", ")
	}
	return fmt.Sprintf("%s +%d", strings.Join(kinds[:shownKinds], ", "), len(kinds)-shownKinds)
}
