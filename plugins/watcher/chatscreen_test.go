package watcher

import (
	"fmt"
	"testing"

	"github.com/ghmeier/pr-tui/internal/plugin"
)

func chatOf(fixture *harness) *chatScreen {
	return newChatScreen(plugin.Selection{}, fixture.loop, func(string) bool { return true })
}

func TestChatDoesNotWrapTheConversationAgainWhenNothingChanged(t *testing.T) {
	fixture := newHarness(t, 30)
	fixture.loop.record(turn{reply: "All done."})
	screen := chatOf(fixture)
	screen.View(80, 20)
	drawn := screen.rebuilds

	screen.View(80, 20)

	if screen.rebuilds != drawn {
		t.Fatalf("the chat was wrapped %d more times", screen.rebuilds-drawn)
	}
}

func TestChatWrapsTheConversationAgainWhenTheConversationOrTheWidthChanges(t *testing.T) {
	fixture := newHarness(t, 30)
	screen := chatOf(fixture)
	screen.View(80, 20)
	drawn := screen.rebuilds

	fixture.loop.record(turn{reply: "All done."})
	screen.View(80, 20)
	afterConversation := screen.rebuilds
	screen.View(60, 20)

	if afterConversation != drawn+1 || screen.rebuilds != afterConversation+1 {
		t.Fatalf("rebuilds were %d, then %d, then %d", drawn, afterConversation, screen.rebuilds)
	}
}

func TestChatWrapsTheConversationAgainWhenWakingIsPaused(t *testing.T) {
	fixture := newHarness(t, 30)
	screen := chatOf(fixture)
	screen.View(80, 20)
	drawn := screen.rebuilds

	fixture.loop.togglePause()
	screen.View(80, 20)

	if screen.rebuilds != drawn+1 {
		t.Fatalf("rebuilds were %d, then %d", drawn, screen.rebuilds)
	}
}

func TestChatForgetsTheRepliesOfTurnsTheLoopNoLongerKeeps(t *testing.T) {
	fixture := newHarness(t, 30)
	for index := 0; index < keptTurns; index++ {
		fixture.loop.record(turn{reply: fmt.Sprintf("Reply %d.", index)})
	}
	screen := chatOf(fixture)
	screen.View(80, 20)
	oldest := fixture.loop.conversation().turns[keptTurns-1].sequence

	fixture.loop.record(turn{reply: "One more."})
	screen.View(80, 20)

	if _, kept := screen.replies[oldest]; kept {
		t.Fatalf("the reply of turn %d is still cached", oldest)
	}
	if len(screen.replies) != keptTurns {
		t.Fatalf("%d replies cached, want %d", len(screen.replies), keptTurns)
	}
}
