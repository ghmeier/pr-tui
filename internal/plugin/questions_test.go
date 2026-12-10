package plugin

import (
	"strings"
	"testing"

	"github.com/ghmeier/pr-tui/internal/plugin/plugintest"
)

// askingEffect is an effect that asks a choice named by its question, whose every option runs
// the counter's command.
func askingEffect(question string, count *counter) Effect {
	return Effect{Choice: &Choice{
		Question: question,
		Options:  UnkeyedOptions(sizes),
		Pick:     func(string) Effect { return Effect{Command: count.command} },
	}}
}

func TestChoicesSentBackToBackAreBothAskedInOrderAndEachPickRunsItsOwnEffect(t *testing.T) {
	first, second := &counter{}, &counter{}
	model := modelForBoard(t, boardWithEffect(func(fakeRow) Effect { return Effect{} }))

	plugintest.Send(t, model, effectMessage{board: 0, effect: askingEffect("First?", first)})
	plugintest.Send(t, model, effectMessage{board: 0, effect: askingEffect("Second?", second)})
	askedFirst := statusLine(model)
	plugintest.Press(t, model, "1")
	askedSecond := statusLine(model)
	plugintest.Press(t, model, "2")

	if !strings.Contains(askedFirst, "First?") || !strings.Contains(askedSecond, "Second?") {
		t.Fatalf("questions asked: %q then %q", askedFirst, askedSecond)
	}
	if first.runs != 1 || second.runs != 1 {
		t.Fatalf("runs = %d and %d", first.runs, second.runs)
	}
	if model.mode != boardMode {
		t.Fatalf("no question should be left open")
	}
}

func TestChoiceCancelledWhileAnotherWaitsLetsTheWaitingOneBeAsked(t *testing.T) {
	first, second := &counter{}, &counter{}
	model := modelForBoard(t, boardWithEffect(func(fakeRow) Effect { return Effect{} }))
	plugintest.Send(t, model, effectMessage{board: 0, effect: askingEffect("First?", first)})
	plugintest.Send(t, model, effectMessage{board: 0, effect: askingEffect("Second?", second)})

	plugintest.Press(t, model, "esc")

	if !strings.Contains(statusLine(model), "Second?") || first.runs != 0 {
		t.Fatalf("status = %q, first ran %d times", statusLine(model), first.runs)
	}
}

func TestFollowUpChoiceFromAPickIsAskedBeforeTheWaitingOne(t *testing.T) {
	followUp, waiting := &counter{}, &counter{}
	first := Effect{Choice: &Choice{
		Question: "First?",
		Options:  UnkeyedOptions(sizes),
		Pick:     func(string) Effect { return askingEffect("Follow-up?", followUp) },
	}}
	model := modelForBoard(t, boardWithEffect(func(fakeRow) Effect { return Effect{} }))
	plugintest.Send(t, model, effectMessage{board: 0, effect: first})
	plugintest.Send(t, model, effectMessage{board: 0, effect: askingEffect("Waiting?", waiting)})

	plugintest.Press(t, model, "1")
	askedAfterPick := statusLine(model)
	plugintest.Press(t, model, "1")
	askedAfterFollowUp := statusLine(model)

	if !strings.Contains(askedAfterPick, "Follow-up?") || !strings.Contains(askedAfterFollowUp, "Waiting?") {
		t.Fatalf("questions asked: %q then %q", askedAfterPick, askedAfterFollowUp)
	}
	if followUp.runs != 1 {
		t.Fatalf("the follow-up ran %d times", followUp.runs)
	}
}

func TestConfirmationArrivingWhileAChoiceIsOpenWaitsForTheChoice(t *testing.T) {
	picked, confirmed := &counter{}, &counter{}
	model := modelForBoard(t, boardWithEffect(func(fakeRow) Effect { return Effect{} }))
	plugintest.Send(t, model, effectMessage{board: 0, effect: askingEffect("Size?", picked)})
	plugintest.Send(t, model, effectMessage{board: 0, effect: Effect{Confirm: "Do it?", Command: confirmed.command}})
	askedFirst := statusLine(model)

	plugintest.Press(t, model, "1")
	askedNext := statusLine(model)
	plugintest.Press(t, model, "y")

	if !strings.Contains(askedFirst, "Size?") || !strings.Contains(askedNext, "Do it?") {
		t.Fatalf("questions asked: %q then %q", askedFirst, askedNext)
	}
	if picked.runs != 1 || confirmed.runs != 1 {
		t.Fatalf("runs = %d and %d", picked.runs, confirmed.runs)
	}
}

func TestDecliningAConfirmationLetsTheWaitingQuestionBeAsked(t *testing.T) {
	declined, waiting := &counter{}, &counter{}
	model := modelForBoard(t, boardWithEffect(func(fakeRow) Effect { return Effect{} }))
	plugintest.Send(t, model, effectMessage{board: 0, effect: Effect{Confirm: "Do it?", Command: declined.command}})
	plugintest.Send(t, model, effectMessage{board: 0, effect: askingEffect("Waiting?", waiting)})

	plugintest.Press(t, model, "n")

	if !strings.Contains(statusLine(model), "Waiting?") || declined.runs != 0 {
		t.Fatalf("status = %q, the declined command ran %d times", statusLine(model), declined.runs)
	}
}

// finishedCommands are the CommandFinished messages the screen received.
func finishedCommands(screen *fakeScreen) []CommandFinished {
	var finished []CommandFinished
	for _, message := range screen.received {
		if each, isFinished := message.(CommandFinished); isFinished {
			finished = append(finished, each)
		}
	}
	return finished
}

func TestCommandFromAnOfferedActionReachedThroughAChoiceFinishesWithTheOfferedValue(t *testing.T) {
	count := &counter{}
	choosing := newOffering("choosing")
	choosing.effect = askingEffect("Size?", count)
	value := struct{ text string }{text: "hello"}
	var selection Selection
	var offers []ChoiceOption
	screen := offerScreen(&selection, &offers, choosing.label, value)
	board := boardOpeningScreen(&selection, screen)
	board.Actions = append(board.Actions, choosing.action())
	model := modelForBoard(t, board)

	plugintest.Press(t, model, "x", "o", "1")

	finished := finishedCommands(screen)
	if len(finished) != 1 || finished[0].Offered != value {
		t.Fatalf("finished = %+v, expected the offered value %v", finished, value)
	}
}

func TestCommandNotFromAnOfferFinishesWithoutAnOfferedValue(t *testing.T) {
	count := &counter{}
	var selection Selection
	screen := &fakeScreen{title: "details"}
	model := modelForBoard(t, boardOpeningScreen(&selection, screen))
	plugintest.Press(t, model, "x")

	plugintest.Settle(t, model, selection.Run(Effect{Command: count.command}))

	finished := finishedCommands(screen)
	if len(finished) != 1 || finished[0].Offered != nil {
		t.Fatalf("finished = %+v", finished)
	}
}
