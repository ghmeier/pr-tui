package watcher

import (
	"fmt"
	"strings"
	"testing"

	"github.com/charmbracelet/x/ansi"

	"github.com/ghmeier/pr-tui/internal/plugin"
)

func chatOf(fixture *harness) *chatScreen {
	return newChatScreen(plugin.Selection{}, fixture.loop, func(string) bool { return true })
}

// cacheSentinel replaces the cached reply of the newest turn, so that a View shows it only when the
// reply was served from the cache, which a redraw of the lines does.
func cacheSentinel(screen *chatScreen, fixture *harness) string {
	sentinel := "cached sentinel"
	screen.replies[fixture.loop.conversation().turns[0].sequence] = []string{sentinel}
	return sentinel
}

func TestChatDoesNotDrawTheConversationAgainWhenNothingChanged(t *testing.T) {
	fixture := newHarness(t, 30)
	fixture.loop.record(turn{reply: "Finished"})
	screen := chatOf(fixture)
	screen.View(80, 20)
	sentinel := cacheSentinel(screen, fixture)

	view := screen.View(80, 20)

	if strings.Contains(view, sentinel) {
		t.Fatalf("the conversation was drawn again: %q", view)
	}
}

func TestChatDrawsTheConversationAgainWhenTheLoopChanges(t *testing.T) {
	fixture := newHarness(t, 30)
	screen := chatOf(fixture)
	screen.View(80, 20)

	fixture.loop.record(turn{reply: "Finished"})
	afterTurn := screen.View(80, 20)
	fixture.loop.togglePause()
	afterPause := screen.View(80, 20)

	if !strings.Contains(afterTurn, "Finished") || !strings.Contains(afterPause, "Paused") {
		t.Fatalf("after a turn: %q, after pausing: %q", afterTurn, afterPause)
	}
}

func TestChatWrapsTheConversationAgainWhenTheWidthChanges(t *testing.T) {
	fixture := newHarness(t, 30)
	fixture.loop.record(turn{reply: "Finished"})
	screen := chatOf(fixture)
	screen.View(80, 20)
	sentinel := cacheSentinel(screen, fixture)

	view := screen.View(60, 20)

	if strings.Contains(view, sentinel) || !strings.Contains(view, "Finished") {
		t.Fatalf("the conversation was not wrapped again: %q", view)
	}
}

func TestChatShowsTheNewestLineAfterTheHeightShrinks(t *testing.T) {
	fixture := newHarness(t, 30)
	for number := 1; number <= 40; number++ {
		fixture.loop.record(turn{reply: fmt.Sprintf("reply number %d", number)})
	}
	screen := chatOf(fixture)
	screen.View(80, 40)

	view := screen.View(80, 10)

	lines := strings.Split(ansi.Strip(view), "\n")
	if newest := strings.TrimSpace(lines[len(lines)-2]); !strings.Contains(newest, "reply number 40") {
		t.Fatalf("the last line drawn above the input is %q, expected the newest reply: %q", newest, lines)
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

func TestChatStartsNoTimerWhileTheLoopHasNoWork(t *testing.T) {
	fixture := newHarness(t, 30)

	command := chatOf(fixture).Init()

	if command != nil {
		t.Fatal("the chat started a timer with nothing to watch")
	}
}

func TestChatStartsNoTimerForMessagesThatWaitWhilePaused(t *testing.T) {
	fixture := newHarness(t, 30)
	fixture.loop.paused = true
	fixture.loop.messages = []string{"Look at the build."}

	command := chatOf(fixture).Init()

	if command != nil {
		t.Fatal("the chat started a timer for messages that no turn will take")
	}
}

func TestChatTicksUntilTheTurnEndsAndThenStops(t *testing.T) {
	fixture := newHarness(t, 30)
	fixture.loop.messages = []string{"Look at the build."}
	screen := chatOf(fixture)
	started := screen.Init()
	fixture.loop.take()

	_, whileWorking := screen.Update(chatTick{})
	fixture.loop.record(turn{reply: "Done."})
	_, afterTurn := screen.Update(chatTick{})

	if started == nil || whileWorking == nil {
		t.Fatalf("the chat stopped ticking too early: started %v, while working %v", started != nil, whileWorking != nil)
	}
	if afterTurn != nil {
		t.Fatal("the chat kept ticking after the turn ended")
	}
}

func TestChatStartsTickingWhenWokenForWorkThatArrivedAfterItStopped(t *testing.T) {
	fixture := newHarness(t, 30)
	screen := chatOf(fixture)
	screen.Init()
	fixture.loop.messages = []string{"Look at the build."}

	_, command := screen.Update(chatWake{})

	if command == nil {
		t.Fatal("the chat did not start ticking when woken")
	}
}

func TestChatStartsOnlyOneTimerWhenWokenWhileTicking(t *testing.T) {
	fixture := newHarness(t, 30)
	fixture.loop.messages = []string{"Look at the build."}
	screen := chatOf(fixture)
	screen.Init()

	_, command := screen.Update(chatWake{})

	if command != nil {
		t.Fatal("a second timer started")
	}
}
