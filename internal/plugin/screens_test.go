package plugin

import (
	"errors"
	"reflect"
	"strings"
	"testing"

	tea "github.com/charmbracelet/bubbletea"
	"github.com/charmbracelet/x/ansi"

	"github.com/ghmeier/pr-tui/internal/plugin/plugintest"
	"github.com/ghmeier/pr-tui/internal/ui"
)

// boardOpeningScreen is a board whose action on "x" opens the screen and keeps the selection
// it was given, so that the screen can run effects for it.
func boardOpeningScreen(selection *Selection, screen Screen) Board {
	board := groceryBoard(newRowSource(groceries()...))
	board.Actions = []Action{{Key: "x", Run: func(given Selection) Effect {
		*selection = given
		return Effect{Screen: screen}
	}}}
	return board
}

// modelWithScreen opens the screen from an action on "x".
func modelWithScreen(t *testing.T, screen Screen) *Model {
	t.Helper()
	model := modelForBoard(t, boardWithEffect(func(fakeRow) Effect { return Effect{Screen: screen} }))
	plugintest.Press(t, model, "x")
	return model
}

func TestScreenShowsInPlaceOfTheBoardAndIsPassedTheWindowSize(t *testing.T) {
	screen := &fakeScreen{title: "details"}
	model := modelWithScreen(t, screen)

	plugintest.Resize(t, model, 90, 25)

	if lines(model)[0] != "screen "+screen.title || screen.width != 90 || screen.height != 23 {
		t.Fatalf("view = %q, the screen was drawn at %dx%d", screenText(model), screen.width, screen.height)
	}
}

func TestScreenGetsEveryKeyIncludingTheBoardsAndTheQuitKey(t *testing.T) {
	screen := &fakeScreen{title: "details"}
	model := modelWithScreen(t, screen)

	plugintest.Press(t, model, "q", "j", "f", "r")

	if !reflect.DeepEqual(screen.receivedKeys(), []string{"q", "j", "f", "r"}) {
		t.Fatalf("the screen received %v", screen.receivedKeys())
	}
	if plugintest.Quits(model, "q") {
		t.Fatalf("q should go to the screen, not quit")
	}
}

func TestBoardDoesNotSeeKeysWhileAScreenIsOpen(t *testing.T) {
	source := newRowSource(groceries()...)
	board := groceryBoard(source)
	board.Actions = []Action{{Key: "x", Run: func(Selection) Effect { return Effect{Screen: &fakeScreen{title: "details"}} }}}
	model := modelForBoard(t, board)
	plugintest.Press(t, model, "x")
	before := source.loadCount()

	plugintest.Press(t, model, "r", "down")

	cursor := model.current().cursor
	if source.loadCount() != before || cursor != 0 {
		t.Fatalf("reloads = %d, cursor = %d", source.loadCount()-before, cursor)
	}
}

func TestCtrlCQuitsEvenWhileAScreenIsOpen(t *testing.T) {
	screen := &fakeScreen{title: "details"}
	model := modelWithScreen(t, screen)

	if !plugintest.Quits(model, "ctrl+c") || len(screen.receivedKeys()) != 0 {
		t.Fatalf("ctrl+c should quit without reaching the screen, which received %v", screen.receivedKeys())
	}
}

func TestScreenClosesWhenItsUpdateReturnsNil(t *testing.T) {
	model := modelWithScreen(t, &fakeScreen{title: "details"})

	plugintest.Press(t, model, "esc")

	if len(model.screens) != 0 || !strings.Contains(screenText(model), "Name") {
		t.Fatalf("the board should be back:\n%s", screenText(model))
	}
}

func TestScreenReplacedByItsUpdateStaysOnTheStackInPlace(t *testing.T) {
	replacement := &fakeScreen{title: "replacement"}
	original := &fakeScreen{title: "original", onKey: func(key string) (Screen, tea.Cmd, bool) {
		return replacement, nil, key == "n"
	}}
	model := modelWithScreen(t, original)

	plugintest.Press(t, model, "n")

	if lines(model)[0] != "screen "+replacement.title || len(model.screens) != 1 {
		t.Fatalf("view = %q with %d screens", screenText(model), len(model.screens))
	}
}

func TestScreenCanOpenAnotherScreenOnTopOfItselfAndReturnToIt(t *testing.T) {
	top := &fakeScreen{title: "top"}
	bottom := &fakeScreen{title: "bottom"}
	var selection Selection
	model := modelForBoard(t, boardOpeningScreen(&selection, bottom))
	plugintest.Press(t, model, "x")
	bottom.onKey = func(key string) (Screen, tea.Cmd, bool) {
		return bottom, selection.Run(Effect{Screen: top}), key == "p"
	}

	plugintest.Press(t, model, "p")
	opened := lines(model)[0]
	plugintest.Press(t, model, "esc")

	if opened != "screen "+top.title || lines(model)[0] != "screen "+bottom.title {
		t.Fatalf("opened view = %q, view after closing the top screen = %q", opened, lines(model)[0])
	}
}

func commandFinishedMessages(screen *fakeScreen) []CommandFinished {
	var finished []CommandFinished
	for _, message := range screen.received {
		if message, isFinished := message.(CommandFinished); isFinished {
			finished = append(finished, message)
		}
	}
	return finished
}

// screenRunningACommand opens a screen whose key "c" runs the command through its selection.
func screenRunningACommand(t *testing.T, command func() error) (*Model, *fakeScreen) {
	t.Helper()
	var selection Selection
	screen := &fakeScreen{title: "details"}
	model := modelForBoard(t, boardOpeningScreen(&selection, screen))
	plugintest.Press(t, model, "x")
	screen.onKey = func(key string) (Screen, tea.Cmd, bool) {
		return screen, selection.Run(Effect{Command: command}), key == "c"
	}
	return model, screen
}

func TestOpenScreenIsToldWhenACommandSucceeds(t *testing.T) {
	model, screen := screenRunningACommand(t, func() error { return nil })

	plugintest.Press(t, model, "c")

	if finished := commandFinishedMessages(screen); len(finished) != 1 || finished[0].Err != nil {
		t.Fatalf("the screen was told %+v", finished)
	}
}

func TestOpenScreenIsToldWhyACommandFailed(t *testing.T) {
	failure := errors.New("cannot do that")
	model, screen := screenRunningACommand(t, func() error { return failure })

	plugintest.Press(t, model, "c")

	if finished := commandFinishedMessages(screen); len(finished) != 1 || finished[0].Err != failure {
		t.Fatalf("the screen was told %+v", finished)
	}
}

func TestScreenIsNotToldOfACommandThatHasNotFinished(t *testing.T) {
	model, screen := screenRunningACommand(t, func() error { return nil })

	plugintest.Press(t, model, "j")

	if finished := commandFinishedMessages(screen); len(finished) != 0 {
		t.Fatalf("the screen was told %+v", finished)
	}
}

func TestOpenedScreenRunsItsInit(t *testing.T) {
	started := false
	top := &fakeScreen{title: "top", init: func() tea.Msg {
		started = true
		return nil
	}}
	model := modelForBoard(t, groceryBoard(newRowSource(groceries()...)))

	plugintest.Send(t, model, effectMessage{board: 0, effect: Effect{Screen: top}})

	if !started || len(model.screens) != 1 {
		t.Fatalf("init ran = %v, screens = %d", started, len(model.screens))
	}
}

// orderedScreen reports to a shared list, in the order screens are updated, that it received
// a message.
type orderedScreen struct {
	fakeScreen
	order *[]string
}

func (screen *orderedScreen) Update(message tea.Msg) (Screen, tea.Cmd) {
	if _, isOurs := message.(screenMessage); isOurs {
		*screen.order = append(*screen.order, screen.title)
	}
	return screen, nil
}

func TestMessageTheHostDoesNotKnowReachesEveryScreenTopFirst(t *testing.T) {
	var order []string
	bottom := &orderedScreen{fakeScreen: fakeScreen{title: "bottom"}, order: &order}
	top := &orderedScreen{fakeScreen: fakeScreen{title: "top"}, order: &order}
	model := modelWithScreen(t, bottom)
	plugintest.Send(t, model, effectMessage{board: 0, effect: Effect{Screen: top}})

	plugintest.Send(t, model, screenMessage{})

	if !reflect.DeepEqual(order, []string{top.title, bottom.title}) {
		t.Fatalf("screens updated in the order %v", order)
	}
}

func TestScreenBelowTheTopOneClosesItselfWhenItsOwnMessageArrives(t *testing.T) {
	top := &fakeScreen{title: "top"}
	model := modelWithScreen(t, &closingOnMessageScreen{})
	plugintest.Send(t, model, effectMessage{board: 0, effect: Effect{Screen: top}})

	plugintest.Send(t, model, bottomClosesMessage{})

	if len(model.screens) != 1 || model.screens[0] != Screen(top) {
		t.Fatalf("screens = %v, expected only the top screen to remain", model.screens)
	}
}

type bottomClosesMessage struct{}

// closingOnMessageScreen closes itself when it receives bottomClosesMessage.
type closingOnMessageScreen struct{}

func (*closingOnMessageScreen) Init() tea.Cmd { return nil }

func (screen *closingOnMessageScreen) Update(message tea.Msg) (Screen, tea.Cmd) {
	if _, isClosing := message.(bottomClosesMessage); isClosing {
		return nil, nil
	}
	return screen, nil
}

func (*closingOnMessageScreen) View(int, int) string { return "closing screen" }

func (*closingOnMessageScreen) Help() []string { return nil }

func (*closingOnMessageScreen) Status() string { return "" }

func TestMessageIsNotDeliveredToAnyScreenWhenNoneIsOpen(t *testing.T) {
	model := modelForBoard(t, groceryBoard(newRowSource(groceries()...)))

	_, command := model.Update(screenMessage{target: "nobody"})

	if command != nil {
		t.Fatalf("a message with no screen open should do nothing")
	}
}

func TestScreenCommandsRunAndTheirMessagesReturnToTheScreen(t *testing.T) {
	var screen *fakeScreen
	answer := screenMessage{target: "details"}
	screen = &fakeScreen{title: "details", onKey: func(key string) (Screen, tea.Cmd, bool) {
		return screen, func() tea.Msg { return answer }, key == "g"
	}}
	model := modelWithScreen(t, screen)

	plugintest.Press(t, model, "g")

	if len(screen.received) != 1 || screen.received[0] != answer {
		t.Fatalf("the screen received %v", screen.received)
	}
}

func TestScreenNoticeShowsOnTheBoardOnceTheScreenIsGone(t *testing.T) {
	notice := "Diff failed: it broke"
	var selection Selection
	screen := &fakeScreen{title: "details"}
	screen.onKey = func(key string) (Screen, tea.Cmd, bool) {
		return nil, selection.Run(Effect{Notice: notice}), key == "n"
	}
	model := modelForBoard(t, boardOpeningScreen(&selection, screen))
	plugintest.Press(t, model, "x")

	plugintest.Press(t, model, "n")

	if !strings.Contains(statusLine(model), notice) {
		t.Fatalf("status = %q", statusLine(model))
	}
}

func TestNoticeRunFromAScreensCommandAppearsOnTheScreensBoardAfterSwitchingTabs(t *testing.T) {
	notice := "Failed: editor broke"
	var selection Selection
	var slowCommand tea.Cmd
	screen := &fakeScreen{title: "details"}
	screen.onKey = func(key string) (Screen, tea.Cmd, bool) {
		slowCommand = selection.Run(Effect{Notice: notice})
		return screen, nil, key == "v"
	}
	first := boardOpeningScreen(&selection, screen)
	second := groceryBoard(newRowSource(groceries()...))
	second.Name, second.Title = "pantry", "Pantry"
	model := modelFor(t, boardPlugin("shop", first), boardPlugin("larder", second))
	plugintest.Press(t, model, "x", "v", "esc", "tab")

	plugintest.Settle(t, model, slowCommand)

	if model.boards[0].notice != notice || model.boards[1].notice != "" {
		t.Fatalf("notice of the first board = %q, of the second board = %q", model.boards[0].notice, model.boards[1].notice)
	}
}

// modelWithScreenRunning opens a screen from the action on "x" that runs the effect when "g"
// is pressed.
func modelWithScreenRunning(t *testing.T, source *rowSource, effect Effect) *Model {
	t.Helper()
	var selection Selection
	screen := &fakeScreen{title: "details"}
	screen.onKey = func(key string) (Screen, tea.Cmd, bool) {
		return screen, selection.Run(effect), key == "g"
	}
	board := boardOpeningScreen(&selection, screen)
	board.Load = source.load
	model := modelForBoard(t, board)
	plugintest.Press(t, model, "x")
	return model
}

func TestScreenCanRunAnEffectThatAsksFirstAndThenRunsItsCommandAndRefreshes(t *testing.T) {
	source := newRowSource(groceries()...)
	count := &counter{}
	question := "Really?"
	model := modelWithScreenRunning(t, source, Effect{Confirm: question, Command: count.command, Refresh: true})
	loadsBefore := source.loadCount()

	plugintest.Press(t, model, "g")
	asked := statusLine(model)
	ranBeforeAnswer := count.runs
	plugintest.Press(t, model, "y")

	if !strings.Contains(asked, question) || ranBeforeAnswer != 0 {
		t.Fatalf("status = %q, command runs before the answer = %d", asked, ranBeforeAnswer)
	}
	if count.runs != 1 || source.loadCount() != loadsBefore+1 {
		t.Fatalf("command runs = %d, reloads = %d", count.runs, source.loadCount()-loadsBefore)
	}
}

func TestScreenEffectThatIsDeclinedRunsNothing(t *testing.T) {
	source := newRowSource(groceries()...)
	count := &counter{}
	model := modelWithScreenRunning(t, source, Effect{Confirm: "Really?", Command: count.command, Refresh: true})
	loadsBefore := source.loadCount()

	plugintest.Press(t, model, "g", "n")

	if count.runs != 0 || source.loadCount() != loadsBefore {
		t.Fatalf("command runs = %d, reloads = %d", count.runs, source.loadCount()-loadsBefore)
	}
}

func TestScreenEffectCommandFailureShowsFailedOnTheScreensStatusLine(t *testing.T) {
	count := &counter{err: errorForTests}
	model := modelWithScreenRunning(t, newRowSource(groceries()...), Effect{Command: count.command})

	plugintest.Press(t, model, "g")

	if !strings.Contains(statusLine(model), "Failed: "+errorForTests.Error()) {
		t.Fatalf("status = %q", statusLine(model))
	}
}

func lastLine(model *Model) string {
	return lines(model)[len(lines(model))-1]
}

// screenRunningAction is a screen that runs the board's action with the key whenever it
// receives "g".
func screenRunningAction(selection *Selection, key string) *fakeScreen {
	screen := &fakeScreen{title: "details"}
	screen.onKey = func(pressed string) (Screen, tea.Cmd, bool) {
		return screen, selection.RunAction(key), pressed == "g"
	}
	return screen
}

// modelWithScreenRunningAction opens, from the action on "x", a screen whose "g" runs the
// board's action on "t", which returns the effect built for the row it ran on.
func modelWithScreenRunningAction(t *testing.T, source *rowSource, effect func(row fakeRow) Effect) (*Model, *fakeScreen) {
	t.Helper()
	var selection Selection
	screen := screenRunningAction(&selection, "t")
	board := boardOpeningScreen(&selection, screen)
	board.Load = source.load
	board.Actions = append(board.Actions, Action{Key: "t", Run: func(given Selection) Effect {
		return effect(given.Row.(fakeRow))
	}})
	model := modelForBoard(t, board)
	plugintest.Press(t, model, "x")
	return model, screen
}

func TestRunActionRunsTheActionOnTheBoardsCurrentRowAfterAReload(t *testing.T) {
	source := newRowSource(groceries()...)
	var ranOn []fakeRow
	model, _ := modelWithScreenRunningAction(t, source, func(row fakeRow) Effect {
		ranOn = append(ranOn, row)
		return Effect{}
	})
	renamed := fruit("apple-key", "green apple")
	source.set(renamed, vegetable("broccoli-key", "broccoli"))
	plugintest.Settle(t, model, model.RefreshAll())

	plugintest.Press(t, model, "g")

	if len(ranOn) != 1 || ranOn[0] != renamed {
		t.Fatalf("the action ran on %v, expected the reloaded row %v", ranOn, renamed)
	}
}

func TestRunActionRunsTheActionOnTheOriginalRowWhenTheBoardNoLongerHasIt(t *testing.T) {
	source := newRowSource(groceries()...)
	original := groceries()[0].(fakeRow)
	var ranOn []fakeRow
	model, _ := modelWithScreenRunningAction(t, source, func(row fakeRow) Effect {
		ranOn = append(ranOn, row)
		return Effect{}
	})
	source.set(vegetable("broccoli-key", "broccoli"))
	plugintest.Settle(t, model, model.RefreshAll())

	plugintest.Press(t, model, "g")

	if len(ranOn) != 1 || ranOn[0] != original {
		t.Fatalf("the action ran on %v, expected the original row %v", ranOn, original)
	}
}

func TestRunActionFindsARowThatTheFiltersHide(t *testing.T) {
	source := newRowSource(groceries()...)
	renamed := fruit("apple-key", "green apple")
	var ranOn []fakeRow
	model, _ := modelWithScreenRunningAction(t, source, func(row fakeRow) Effect {
		ranOn = append(ranOn, row)
		return Effect{}
	})
	model.boards[0].facets[0].selected["fruit"] = false
	model.boards[0].applyFilters()
	source.set(renamed)
	plugintest.Settle(t, model, model.RefreshAll())

	plugintest.Press(t, model, "g")

	if len(ranOn) != 1 || ranOn[0] != renamed {
		t.Fatalf("the action ran on %v, expected the hidden row %v", ranOn, renamed)
	}
}

func TestRunActionWithAKeyTheBoardHasNoActionForDoesNothing(t *testing.T) {
	var selection Selection
	screen := screenRunningAction(&selection, "unbound")
	model := modelForBoard(t, boardOpeningScreen(&selection, screen))
	plugintest.Press(t, model, "x")

	plugintest.Press(t, model, "g")

	if model.mode != boardMode || lines(model)[0] != "screen "+screen.title || len(model.screens) != 1 {
		t.Fatalf("view = %q, mode = %v", screenText(model), model.mode)
	}
}

func TestQuestionFromRunActionShowsBeneathTheScreenAndYCarriesItOut(t *testing.T) {
	count := &counter{}
	question := "Really?"
	model, screen := modelWithScreenRunningAction(t, newRowSource(groceries()...), func(fakeRow) Effect {
		return Effect{Confirm: question, Command: count.command}
	})

	plugintest.Press(t, model, "g")
	asked := lines(model)
	ranBeforeAnswer := count.runs
	plugintest.Press(t, model, "y")

	if asked[0] != "screen "+screen.title || !strings.Contains(asked[len(asked)-2], question) || ranBeforeAnswer != 0 {
		t.Fatalf("view while asking = %q, command runs before the answer = %d", asked, ranBeforeAnswer)
	}
	if count.runs != 1 || len(model.screens) != 1 {
		t.Fatalf("command runs = %d, screens = %d", count.runs, len(model.screens))
	}
}

func TestQuestionFromRunActionDeclinedWithNRunsNothingAndLeavesTheScreenOpen(t *testing.T) {
	count := &counter{}
	model, screen := modelWithScreenRunningAction(t, newRowSource(groceries()...), func(fakeRow) Effect {
		return Effect{Confirm: "Really?", Command: count.command}
	})

	plugintest.Press(t, model, "g", "n")

	if count.runs != 0 || len(model.screens) != 1 || lines(model)[0] != "screen "+screen.title {
		t.Fatalf("command runs = %d, view = %q", count.runs, screenText(model))
	}
}

func TestKeysDoNotReachTheScreenWhileAQuestionIsPending(t *testing.T) {
	model, screen := modelWithScreenRunningAction(t, newRowSource(groceries()...), func(fakeRow) Effect {
		return Effect{Confirm: "Really?"}
	})
	plugintest.Press(t, model, "g")

	plugintest.Press(t, model, "q", "j", "x")

	if len(screen.receivedKeys()) != 0 || plugintest.Quits(model, "q") {
		t.Fatalf("the screen received %v", screen.receivedKeys())
	}
	if model.mode != confirmMode {
		t.Fatalf("the question should still be pending")
	}
}

func TestKeyPressOnAScreenClearsTheNoticeOfItsBoard(t *testing.T) {
	notice := "Saved"
	model, screen := modelWithScreenRunningAction(t, newRowSource(groceries()...), func(fakeRow) Effect {
		return Effect{Notice: notice}
	})
	screen.status = "file 2 of 5"
	plugintest.Press(t, model, "g")
	shown := statusLine(model)

	plugintest.Press(t, model, "j")

	if shown != notice || statusLine(model) != screen.status {
		t.Fatalf("status = %q after the action and %q after the next key", shown, statusLine(model))
	}
}

func TestScreenStatusShowsDimAboveTheHelpLineWhichEndsInEscBack(t *testing.T) {
	var selection Selection
	screen := &fakeScreen{title: "details", status: "file 2 of 5", help: []string{"j", "next"}}
	model := modelForBoard(t, boardOpeningScreen(&selection, screen))

	plugintest.Press(t, model, "x")

	view := model.View()
	if !strings.Contains(view, ui.DimStyle.Render(screen.status)) || statusLine(model) != screen.status {
		t.Fatalf("view:\n%s", view)
	}
	if help := helpLine(model); help != ansi.Strip(ui.HelpLine("j", "next", "esc", "back")) {
		t.Fatalf("help = %q", help)
	}
}

func TestBoardNoticeReplacesTheScreenStatusAndAddsNoLine(t *testing.T) {
	notice := "Working on it"
	model, screen := modelWithScreenRunningAction(t, newRowSource(groceries()...), func(fakeRow) Effect {
		return Effect{Notice: notice}
	})
	screen.status = "file 2 of 5"
	plugintest.Resize(t, model, 90, 25)

	plugintest.Press(t, model, "g")

	if statusLine(model) != notice || len(lines(model)) != 25 || screen.height != 23 {
		t.Fatalf("status = %q, the view has %d lines, the screen was drawn %d high", statusLine(model), len(lines(model)), screen.height)
	}
}

func TestShortScreenIsPaddedToTheHeightOfTheTerminal(t *testing.T) {
	model := modelWithScreen(t, &fakeScreen{title: "details", help: []string{"j", "next"}})

	plugintest.Resize(t, model, 90, 25)

	if len(lines(model)) != 25 || !strings.Contains(helpLine(model), "esc back") {
		t.Fatalf("the view has %d lines:\n%s", len(lines(model)), screenText(model))
	}
}

func TestLongScreenLineIsCutToTheWidthOfTheTerminal(t *testing.T) {
	model := modelWithScreen(t, &fakeScreen{title: "details", text: strings.Repeat("long ", 40)})

	plugintest.Resize(t, model, 40, 25)

	if first := lines(model)[0]; ansi.StringWidth(first) != 40 || !strings.HasSuffix(first, "…") {
		t.Fatalf("first line = %q", first)
	}
}
