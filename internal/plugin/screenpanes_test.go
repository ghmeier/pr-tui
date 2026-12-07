package plugin

import (
	"slices"
	"strings"
	"testing"

	tea "github.com/charmbracelet/bubbletea"

	"github.com/ghmeier/pr-tui/internal/plugin/plugintest"
)

// screenPaneBoard is a board of the sections tab that a screen draws.
func screenPaneBoard(name string, weight int, screen Screen) Board {
	return Board{Name: name, Title: name, Tab: sectionsTab, Weight: weight, Screen: func(Selection) Screen { return screen }}
}

// paneModel is a wide model of the given boards of the sections tab, followed by a tab of its own.
func paneModel(t *testing.T, boards ...Board) *Model {
	t.Helper()
	model := modelFor(t, boardsPlugin(append(boards, soloBoard())...))
	plugintest.Resize(t, model, 200, 30)
	return model
}

func TestPanesShareTheWidthOfTheirRowByWeight(t *testing.T) {
	wide := sectionBoard("wide", "Wide", newRowSource(groceries()...))
	wide.Weight = 2
	narrow := sectionBoard("narrow", "Narrow", newRowSource(groceries()...))
	narrow.Weight = 1
	model := modelFor(t, boardsPlugin(wide, narrow))
	plugintest.Resize(t, model, 121, 30)

	header := lineWith(model, "Name")

	usable := 120
	if separator := strings.Index(header, paneSeparator); separator != usable*wide.Weight/(wide.Weight+narrow.Weight) {
		t.Fatalf("the first pane ends at column %d: %q", separator, header)
	}
}

func TestScreenPaneDrawsItsViewBesideATablePane(t *testing.T) {
	screen := &fakeScreen{text: strings.TrimSpace(strings.Repeat("chat-line\n", 30))}
	model := paneModel(t, screenPaneBoard("chat", 2, screen), sectionBoard("fresh", "Fresh", newRowSource(groceries()...)))

	header := lineWith(model, "Name")

	if !strings.Contains(header, "chat-line") || !strings.Contains(header, paneSeparator) {
		t.Fatalf("the table header is not beside the screen: %q", header)
	}
}

func TestScreenPaneIsDrawnAtTheSizeOfItsPane(t *testing.T) {
	screen := &fakeScreen{}
	model := paneModel(t, screenPaneBoard("chat", 2, screen), sectionBoard("fresh", "Fresh", newRowSource(groceries()...)))

	model.View()

	if pane := model.paneOf(0); screen.width != pane.width || screen.height != pane.screenRows() {
		t.Fatalf("the screen was drawn at %dx%d in the pane %+v", screen.width, screen.height, pane)
	}
}

func TestLeftAndRightMoveTheFocusOffAScreenPaneThatIsNotTyping(t *testing.T) {
	screen := &fakeScreen{}
	model := paneModel(t, screenPaneBoard("chat", 2, screen), sectionBoard("fresh", "Fresh", newRowSource(groceries()...)))

	plugintest.Press(t, model, "right")
	afterRight := focusedTitle(model)
	plugintest.Press(t, model, "h")

	if afterRight != "Fresh" || focusedTitle(model) != "chat" || len(screen.receivedKeys()) != 0 {
		t.Fatalf("focus = %q after right and %q after h, the screen got %v", afterRight, focusedTitle(model), screen.receivedKeys())
	}
}

func TestLeftAndRightReachATypingScreenPaneAndKeepTheFocus(t *testing.T) {
	screen := &fakeScreen{typing: true}
	model := paneModel(t, screenPaneBoard("chat", 2, screen), sectionBoard("fresh", "Fresh", newRowSource(groceries()...)))

	plugintest.Press(t, model, "right", "l")

	if focusedTitle(model) != "chat" || !slices.Equal(screen.receivedKeys(), []string{"right", "l"}) {
		t.Fatalf("focus = %q, the screen got %v", focusedTitle(model), screen.receivedKeys())
	}
}

func TestQQuitsFromAScreenPaneThatIsNotTyping(t *testing.T) {
	screen := &fakeScreen{}
	model := paneModel(t, screenPaneBoard("chat", 2, screen), sectionBoard("fresh", "Fresh", newRowSource(groceries()...)))

	quit := plugintest.Quits(model, "q")

	if !quit || len(screen.receivedKeys()) != 0 {
		t.Fatalf("q quit = %v, the screen got %v", quit, screen.receivedKeys())
	}
}

func TestQReachesATypingScreenPaneAndDoesNotQuit(t *testing.T) {
	screen := &fakeScreen{typing: true}
	model := paneModel(t, screenPaneBoard("chat", 2, screen), sectionBoard("fresh", "Fresh", newRowSource(groceries()...)))

	quit := plugintest.Quits(model, "q")

	if quit || !slices.Equal(screen.receivedKeys(), []string{"q"}) {
		t.Fatalf("q quit = %v, the screen got %v", quit, screen.receivedKeys())
	}
}

func TestHelpUnderAScreenPaneDoesNotRepeatTheTabBarsKeys(t *testing.T) {
	screen := &fakeScreen{help: []string{"enter", "message"}}
	model := paneModel(t, screenPaneBoard("chat", 2, screen), sectionBoard("fresh", "Fresh", newRowSource(groceries()...)))

	help := lineWith(model, "message")

	if strings.Contains(help, "next tab") || !strings.Contains(help, "section") || !strings.Contains(help, "quit") {
		t.Fatalf("help = %q", help)
	}
}

func TestHelpUnderATypingScreenPaneLeavesOutTheKeysItTakes(t *testing.T) {
	screen := &fakeScreen{help: []string{"enter", "send"}, typing: true}
	model := paneModel(t, screenPaneBoard("chat", 2, screen), sectionBoard("fresh", "Fresh", newRowSource(groceries()...)))

	help := lineWith(model, "send")

	if strings.Contains(help, "section") || strings.Contains(help, "quit") {
		t.Fatalf("help = %q", help)
	}
}

func TestTabSwitchesTabsFromAScreenPaneWithoutReachingTheScreen(t *testing.T) {
	screen := &fakeScreen{}
	model := paneModel(t, screenPaneBoard("chat", 2, screen), sectionBoard("fresh", "Fresh", newRowSource(groceries()...)))

	plugintest.Press(t, model, "tab")

	if focusedTitle(model) != "Solo" || len(screen.receivedKeys()) != 0 {
		t.Fatalf("focus = %q, the screen got %v", focusedTitle(model), screen.receivedKeys())
	}
}

func TestScreenPaneThatAnswersNilPassesTheFocusOnAndKeepsDrawing(t *testing.T) {
	screen := &fakeScreen{text: "chat-line"}
	model := paneModel(t, screenPaneBoard("chat", 2, screen), sectionBoard("fresh", "Fresh", newRowSource(groceries()...)))

	plugintest.Press(t, model, "esc")

	if focusedTitle(model) != "Fresh" || lineWith(model, "chat-line") == "" {
		t.Fatalf("focus = %q after esc, screen:\n%s", focusedTitle(model), screenText(model))
	}
}

func TestMessageTheHostDoesNotHandleReachesAScreenPaneWhoseTabIsHidden(t *testing.T) {
	screen := &fakeScreen{}
	model := paneModel(t, screenPaneBoard("chat", 2, screen), sectionBoard("fresh", "Fresh", newRowSource(groceries()...)))
	plugintest.Press(t, model, "tab")

	plugintest.Send(t, model, screenMessage{target: "chat"})

	if len(screen.received) != 1 || screen.received[0] != (screenMessage{target: "chat"}) {
		t.Fatalf("the screen received %v", screen.received)
	}
}

func TestClickInAScreenPaneFocusesItAndGivesTheScreenPaneRelativePositions(t *testing.T) {
	screen := &fakeScreen{}
	model := paneModel(t, sectionBoard("fresh", "Fresh", newRowSource(groceries()...)), screenPaneBoard("chat", 1, screen))
	pane := model.paneOf(1)
	const column, line = 3, 2

	plugintest.Click(t, model, pane.x+column, pane.screenLine()+line)

	var clicks []tea.MouseMsg
	for _, message := range screen.received {
		if mouse, isMouse := message.(tea.MouseMsg); isMouse && mouse.Action == tea.MouseActionPress {
			clicks = append(clicks, mouse)
		}
	}
	if focusedTitle(model) != "chat" || len(clicks) != 1 || clicks[0].X != column || clicks[0].Y != line {
		t.Fatalf("focus = %q, the screen got the presses %+v", focusedTitle(model), clicks)
	}
}
