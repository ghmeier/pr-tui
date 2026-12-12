package agentplans

import (
	"errors"
	"flag"
	"fmt"
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"sync"
	"testing"

	tea "github.com/charmbracelet/bubbletea"
	"github.com/charmbracelet/lipgloss"
	"github.com/charmbracelet/x/ansi"

	"github.com/ghmeier/pr-tui/internal/plugin"
	"github.com/ghmeier/pr-tui/internal/plugin/plugintest"
	"github.com/ghmeier/pr-tui/internal/shell"
	"github.com/ghmeier/pr-tui/internal/ui"
)

const framedBody = "---\ntitle: Framed plan\nstatus: active\n---\n\n# Framed heading\n\nThe body text.\n"

// openedDocument starts a board with one document and presses enter on it.
func openedDocument(t *testing.T, example doc) (*plugin.Model, string) {
	t.Helper()
	apl := installFakeApl(t, false)
	checkout := apl.newCheckout(t, "storefront", example)
	model := startedModel(t, checkout)
	plugintest.Press(t, model, "enter")
	return model, filepath.Join(checkout, ".apl", example.file)
}

func framedDoc() doc {
	return doc{file: "plan/framed.md", kind: "plan", title: "Framed plan", status: "active", updated: "2026-11-12", body: framedBody}
}

// recordEditor replaces shell.RunUntilExit so that no test starts an editor, and returns what it was
// asked to run.
func recordEditor(t *testing.T) func() [][]string {
	t.Helper()
	var mutex sync.Mutex
	var recorded [][]string
	original := shell.RunUntilExit
	t.Cleanup(func() { shell.RunUntilExit = original })
	shell.RunUntilExit = func(arguments ...string) ([]byte, error) {
		mutex.Lock()
		defer mutex.Unlock()
		recorded = append(recorded, arguments)
		return nil, nil
	}
	return func() [][]string {
		mutex.Lock()
		defer mutex.Unlock()
		return append([][]string{}, recorded...)
	}
}

func TestEnterOpensTheDocumentBodyWithoutItsFrontMatter(t *testing.T) {
	model, _ := openedDocument(t, framedDoc())

	shown := strings.Join(screenLines(model), "\n")

	if !strings.Contains(shown, "Framed heading") || !strings.Contains(shown, "The body text.") {
		t.Fatalf("the body is missing:\n%s", shown)
	}
	if strings.Contains(shown, "status: active") {
		t.Fatalf("the front matter is shown:\n%s", shown)
	}
}

func TestDocumentScreenHeaderNamesTheRepositoryFileAndTitle(t *testing.T) {
	example := framedDoc()
	model, _ := openedDocument(t, example)

	if line := screenLines(model)[0]; !strings.Contains(line, "storefront "+example.file+"  "+example.title) {
		t.Fatalf("header = %q", line)
	}
}

func TestDocumentWithoutFrontMatterShowsItsFirstLine(t *testing.T) {
	model, _ := openedDocument(t, doc{file: "plan/plain.md", kind: "plan", title: "Plain plan", updated: "2026-11-12", body: "First line of text\n\nSecond paragraph\n"})

	if lineWith(model, "First line of text") == "" {
		t.Fatalf("the first line is missing:\n%s", strings.Join(screenLines(model), "\n"))
	}
}

func TestDocumentScreenShowsAPlaceholderOnlyForAnEmptyBody(t *testing.T) {
	withoutText, _ := openedDocument(t, doc{file: "plan/empty.md", kind: "plan", title: "Empty plan", updated: "2026-11-12", body: "---\ntitle: Empty plan\n---\n"})
	withText, _ := openedDocument(t, framedDoc())

	if lineWith(withoutText, "This document is empty.") == "" || lineWith(withText, "This document is empty.") != "" {
		t.Fatalf("empty:\n%s\nwith text:\n%s", strings.Join(screenLines(withoutText), "\n"), strings.Join(screenLines(withText), "\n"))
	}
}

func TestLoadedMessageForAnotherDocumentLeavesTheScreenAlone(t *testing.T) {
	example := framedDoc()
	model, _ := openedDocument(t, example)
	before := model.View()

	plugintest.Send(t, model, documentLoadedMessage{key: "storefront/plan/other.md", body: "Intruding text"})

	if after := model.View(); after != before || lineWith(model, "Intruding text") != "" {
		t.Fatalf("the screen changed:\n%s", strings.Join(screenLines(model), "\n"))
	}
}

func TestDocumentScreenShowsFailureWhenTheFileIsMissing(t *testing.T) {
	apl := installFakeApl(t, false)
	example := framedDoc()
	checkout := apl.newCheckout(t, "storefront", example)
	if err := os.Remove(filepath.Join(checkout, ".apl", example.file)); err != nil {
		t.Fatal(err)
	}
	model := startedModel(t, checkout)

	plugintest.Press(t, model, "enter")

	if lineWith(model, "Failed:") == "" || lineWith(model, "Framed heading") != "" {
		t.Fatalf("screen:\n%s", strings.Join(screenLines(model), "\n"))
	}
}

func TestEscapeClosesTheDocumentScreenAndShowsTheBoard(t *testing.T) {
	example := framedDoc()
	model, _ := openedDocument(t, example)

	plugintest.Press(t, model, "esc")

	if lineWith(model, "Framed heading") != "" || lineWith(model, "Repository") == "" {
		t.Fatalf("screen:\n%s", strings.Join(screenLines(model), "\n"))
	}
}

func TestDocumentScreenHelpLineNamesTheEditor(t *testing.T) {
	model, _ := openedDocument(t, framedDoc())

	if line := lineWith(model, "scroll"); !strings.Contains(line, "v Test Editor") || !strings.Contains(line, "esc back") {
		t.Fatalf("help = %q", line)
	}
}

// messenger is a plugin that adds a message action on "c" to the board, and records the documents
// it ran on.
type messenger struct {
	applies bool
	ranOn   *[]string
}

func (messenger) Name() string { return "messenger" }

func (messenger) Flags(*flag.FlagSet) {}

func (fake messenger) Setup(host *plugin.Host) error {
	host.AddAction(BoardName, plugin.Action{
		Key:     "c",
		Label:   "message session",
		Applies: func(plugin.Selection) bool { return fake.applies },
		Run: func(selection plugin.Selection) plugin.Effect {
			*fake.ranOn = append(*fake.ranOn, selection.Row.(Row).Doc.File)
			return plugin.Effect{}
		},
	})
	return nil
}

// openedDocumentWithMessenger opens a document on a board that the messenger plugin adds to.
func openedDocumentWithMessenger(t *testing.T, fake messenger) *plugin.Model {
	t.Helper()
	apl := installFakeApl(t, false)
	checkout := apl.newCheckout(t, "storefront", framedDoc())
	host := hostWithConfiguration(t, `plugins = ["agent_plans", "messenger"]`+"\n", []plugin.Plugin{&agentPlansPlugin{}, fake}, []string{checkout})
	model := host.Model()
	plugintest.Resize(t, model, 160, 40)
	plugintest.Start(t, model)
	plugintest.Press(t, model, "enter")
	return model
}

func TestDocumentScreenHelpListsTheMessageKeyOnlyWhileTheBoardsActionApplies(t *testing.T) {
	applying := openedDocumentWithMessenger(t, messenger{applies: true, ranOn: new([]string)})
	declining := openedDocumentWithMessenger(t, messenger{applies: false, ranOn: new([]string)})

	if line := lineWith(applying, "scroll"); !strings.Contains(line, "c message session") {
		t.Fatalf("help = %q", line)
	}
	if line := lineWith(declining, "scroll"); strings.Contains(line, "message session") {
		t.Fatalf("help = %q", line)
	}
}

func TestDocumentScreenMessageKeyRunsTheBoardsActionOnTheDocument(t *testing.T) {
	var ranOn []string
	model := openedDocumentWithMessenger(t, messenger{applies: true, ranOn: &ranOn})

	plugintest.Press(t, model, "c")

	if len(ranOn) != 1 || ranOn[0] != framedDoc().file {
		t.Fatalf("the action ran on %v, expected the document %q", ranOn, framedDoc().file)
	}
}

func TestDocumentScreenScrollsThroughALongDocument(t *testing.T) {
	var body strings.Builder
	for number := 1; number <= 100; number++ {
		body.WriteString("Paragraph number " + strings.Repeat("x", number%7) + "\n\n")
	}
	body.WriteString("The very last paragraph\n")
	model, _ := openedDocument(t, doc{file: "plan/long.md", kind: "plan", title: "Long plan", updated: "2026-11-12", body: body.String()})
	if lineWith(model, "The very last paragraph") != "" {
		t.Fatal("the end is visible before scrolling")
	}

	plugintest.Press(t, model, "end")

	if lineWith(model, "The very last paragraph") == "" {
		t.Fatalf("screen:\n%s", strings.Join(screenLines(model), "\n"))
	}
}

func longDocument() doc {
	var body strings.Builder
	for number := 1; number <= 100; number++ {
		fmt.Fprintf(&body, "Paragraph %03d\n\n", number)
	}
	return doc{file: "plan/long.md", kind: "plan", title: "Long plan", updated: "2026-11-12", body: body.String()}
}

func TestDocumentScreenStatusLineShowsWhichLinesAreOnScreen(t *testing.T) {
	model, _ := openedDocument(t, longDocument())

	plugintest.Press(t, model, "pgdown")

	if line := lineWith(model, "lines "); !strings.Contains(line, " of ") || strings.Contains(line, "lines 1–") {
		t.Fatalf("screen:\n%s", strings.Join(screenLines(model), "\n"))
	}
}

func TestDocumentScreenWheelDownScrollsByOneNotch(t *testing.T) {
	model, _ := openedDocument(t, longDocument())
	top := documentColumn(screenLines(model))

	plugintest.Mouse(t, model, tea.MouseButtonWheelDown, tea.MouseActionPress)

	if documentColumn(screenLines(model))[1] != top[1+ui.WheelNotchLines] {
		t.Fatalf("wheel down did not move by a notch:\n%s", strings.Join(screenLines(model), "\n"))
	}
}

func TestDocumentScreenWheelUpScrollsBackByOneNotch(t *testing.T) {
	model, _ := openedDocument(t, longDocument())
	top := screenLines(model)
	plugintest.Mouse(t, model, tea.MouseButtonWheelDown, tea.MouseActionPress)

	plugintest.Mouse(t, model, tea.MouseButtonWheelUp, tea.MouseActionPress)

	if !reflect.DeepEqual(screenLines(model), top) {
		t.Fatalf("wheel up did not return to the top:\n%s", strings.Join(screenLines(model), "\n"))
	}
}

func TestDocumentScreenWheelUpAtTheTopStaysPut(t *testing.T) {
	model, _ := openedDocument(t, longDocument())
	top := screenLines(model)

	plugintest.Mouse(t, model, tea.MouseButtonWheelUp, tea.MouseActionPress)

	if !reflect.DeepEqual(screenLines(model), top) {
		t.Fatalf("wheel up at the top moved the view:\n%s", strings.Join(screenLines(model), "\n"))
	}
}

func TestDocumentScreenWheelDownAtTheEndStaysPut(t *testing.T) {
	model, _ := openedDocument(t, longDocument())
	plugintest.Press(t, model, "end")
	bottom := screenLines(model)

	plugintest.Mouse(t, model, tea.MouseButtonWheelDown, tea.MouseActionPress)

	if !reflect.DeepEqual(screenLines(model), bottom) {
		t.Fatalf("wheel down at the end moved the view:\n%s", strings.Join(screenLines(model), "\n"))
	}
}

func TestDocumentScreenIgnoresMouseEventsThatAreNotWheelPresses(t *testing.T) {
	model, _ := openedDocument(t, longDocument())
	top := screenLines(model)

	plugintest.Mouse(t, model, tea.MouseButtonLeft, tea.MouseActionPress)
	plugintest.Mouse(t, model, tea.MouseButtonWheelDown, tea.MouseActionRelease)

	if !reflect.DeepEqual(screenLines(model), top) {
		t.Fatalf("the view moved:\n%s", strings.Join(screenLines(model), "\n"))
	}
}

func TestVOnTheBoardRunsTheEditorOnTheDocumentFile(t *testing.T) {
	apl := installFakeApl(t, false)
	example := framedDoc()
	checkout := apl.newCheckout(t, "storefront", example)
	recorded := recordEditor(t)
	model := startedModel(t, checkout)

	plugintest.Press(t, model, "v")

	expected := [][]string{{"test-editor", "--wait", filepath.Join(checkout, ".apl", example.file)}}
	if !reflect.DeepEqual(recorded(), expected) {
		t.Fatalf("commands = %v, expected %v", recorded(), expected)
	}
}

func TestVOnTheDocumentScreenRunsTheEditorOnTheDocumentFile(t *testing.T) {
	recorded := recordEditor(t)
	model, path := openedDocument(t, framedDoc())

	plugintest.Press(t, model, "v")

	expected := [][]string{{"test-editor", "--wait", path}}
	if !reflect.DeepEqual(recorded(), expected) {
		t.Fatalf("commands = %v, expected %v", recorded(), expected)
	}
}

func TestWithoutFrontMatterDropsTheBlockAtTheTop(t *testing.T) {
	if body := withoutFrontMatter("---\ntitle: x\n---\nBody\n"); body != "Body\n" {
		t.Fatalf("body = %q", body)
	}
}

func TestWithoutFrontMatterKeepsADocumentThatHasNone(t *testing.T) {
	text := "# Heading\n\n---\n\nAfter a rule\n"

	if body := withoutFrontMatter(text); body != text {
		t.Fatalf("body = %q", body)
	}
}

func TestWithoutFrontMatterKeepsADocumentWhoseBlockIsNeverClosed(t *testing.T) {
	text := "---\ntitle: x\nBody\n"

	if body := withoutFrontMatter(text); body != text {
		t.Fatalf("body = %q", body)
	}
}

func TestOpeningInTheEditorNamesTheFileAndTheEditorInItsNotice(t *testing.T) {
	configured := settings{}
	configured.editor.Name = "Test Editor"
	row := Row{Path: "/checkout/.apl/plan/a.md", Doc: Doc{File: "plan/a.md"}}

	effect := configured.openInEditor(row)

	if expected := "Opening plan/a.md in Test Editor…"; effect.Notice != expected {
		t.Fatalf("notice = %q, expected %q", effect.Notice, expected)
	}
}

const (
	wideScreen   = 160
	narrowScreen = notesShownFrom - 1
)

// openedDocumentWithNotes opens the framed document at the width, with apl printing the notes, or
// failing with the error.
func openedDocumentWithNotes(t *testing.T, width int, notes string, notesError error) *plugin.Model {
	t.Helper()
	apl := installFakeApl(t, false)
	apl.notes, apl.notesError = notes, notesError
	checkout := apl.newCheckout(t, "storefront", framedDoc())
	model := startedModel(t, checkout)
	plugintest.Resize(t, model, width, 40)
	plugintest.Press(t, model, "enter")
	return model
}

func TestDocumentScreenShowsTheNotesBesideTheDocumentNewestFirst(t *testing.T) {
	model := openedDocumentWithNotes(t, wideScreen, cannedNotes, nil)

	shown := strings.Join(screenLines(model), "\n")

	newest := strings.Index(shown, "Step one landed in #12")
	oldest := strings.Index(shown, "Second line of the note")
	if lineWith(model, "Notes") == "" || newest < 0 || oldest < newest {
		t.Fatalf("notes are missing or out of order:\n%s", shown)
	}
	for _, expected := range []string{"Garret Meier", "Avery Quinn", "First line of the note"} {
		if !strings.Contains(shown, expected) {
			t.Fatalf("%q is missing:\n%s", expected, shown)
		}
	}
}

func TestDocumentScreenPutsTheDocumentTheRuleAndTheNotesOnTheSameLines(t *testing.T) {
	model := openedDocumentWithNotes(t, wideScreen, cannedNotes, nil)

	line := lineWith(model, "Framed heading")

	if !strings.Contains(line, notesRule) || !strings.Contains(line, "Notes") {
		t.Fatalf("the heading line = %q, expected the document, the rule, and the panel title", line)
	}
}

func TestDocumentScreenShowsNoNotesPanelOnANarrowScreen(t *testing.T) {
	model := openedDocumentWithNotes(t, narrowScreen, cannedNotes, nil)

	shown := strings.Join(screenLines(model), "\n")

	if lineWith(model, "Framed heading") == "" || strings.Contains(shown, "Step one landed in #12") || strings.Contains(shown, "│") {
		t.Fatalf("screen:\n%s", shown)
	}
}

func TestDocumentScreenSaysSoWhenThereAreNoNotes(t *testing.T) {
	model := openedDocumentWithNotes(t, wideScreen, "", nil)

	if lineWith(model, "No notes yet.") == "" {
		t.Fatalf("screen:\n%s", strings.Join(screenLines(model), "\n"))
	}
}

func TestDocumentScreenShowsLoadingInTheNotesPanelUntilTheNotesArrive(t *testing.T) {
	selection := plugin.Selection{Row: Row{Repository: "storefront", Doc: Doc{File: "plan/a.md"}}}
	screen := newDocumentScreen(settings{}, selection)
	screen.show("The body text.")
	screen.loading = false

	view := ansi.Strip(screen.View(wideScreen, 20))
	screen.Update(notesLoadedMessage{key: screen.row.Key()})
	loaded := ansi.Strip(screen.View(wideScreen, 20))

	if !strings.Contains(view, "Notes") || !strings.Contains(view, "Loading…") || strings.Contains(loaded, "Loading…") {
		t.Fatalf("while loading:\n%s\nafter loading:\n%s", view, loaded)
	}
}

func TestDocumentScreenReportsAFailureToLoadNotesWithoutReplacingTheDocument(t *testing.T) {
	model := openedDocumentWithNotes(t, wideScreen, "", errors.New("apl log exploded\nsecond line"))

	shown := strings.Join(screenLines(model), "\n")

	if !strings.Contains(shown, "Notes failed to load: apl log exploded") || strings.Contains(shown, "second line") {
		t.Fatalf("screen:\n%s", shown)
	}
	if lineWith(model, "Framed heading") == "" || lineWith(model, "Failed:") != "" || lineWith(model, "failed to load.") != "" {
		t.Fatalf("the document was disturbed:\n%s", shown)
	}
}

func TestNotesLoadedMessageForAnotherDocumentLeavesTheNotesAlone(t *testing.T) {
	model := openedDocumentWithNotes(t, wideScreen, cannedNotes, nil)

	plugintest.Send(t, model, notesLoadedMessage{key: "storefront/plan/other.md", notes: []note{{Author: "Intruder", Text: "Intruding note"}}})

	if lineWith(model, "Intruding note") != "" || lineWith(model, "Step one landed in #12") == "" {
		t.Fatalf("screen:\n%s", strings.Join(screenLines(model), "\n"))
	}
}

// documentColumn is what each line shows left of the rule that separates the document from its notes.
func documentColumn(lines []string) []string {
	column := make([]string, len(lines))
	for index, line := range lines {
		column[index], _, _ = strings.Cut(line, "│")
	}
	return column
}

func manyNotes() string {
	var entries []string
	for number := 1; number <= 60; number++ {
		entries = append(entries, fmt.Sprintf(`{"hash":"%040d","date":"2026-12-11T10:00:00-08:00","author":"Author","doc":"plan/long.md","text":"Note number %03d"}`, number, number))
	}
	return `{"entries":[` + strings.Join(entries, ",") + `],"total":60}`
}

func TestDocumentScreenWheelOverTheNotesScrollsThemAndNotTheDocument(t *testing.T) {
	apl := installFakeApl(t, false)
	apl.notes = manyNotes()
	model := startedModel(t, apl.newCheckout(t, "storefront", longDocument()))
	plugintest.Press(t, model, "enter")
	top := screenLines(model)

	plugintest.Send(t, model, tea.MouseMsg{X: wideScreen - 5, Y: 5, Button: tea.MouseButtonWheelDown, Action: tea.MouseActionPress})

	after := screenLines(model)
	if lineWith(model, "Note number 001") != "" {
		t.Fatalf("the notes did not move:\n%s", strings.Join(after, "\n"))
	}
	if !reflect.DeepEqual(documentColumn(after[1:]), documentColumn(top[1:])) {
		t.Fatalf("the document scrolled:\n%s", strings.Join(after, "\n"))
	}
}

func TestDocumentScreenWheelOverTheDocumentLeavesTheNotesAlone(t *testing.T) {
	apl := installFakeApl(t, false)
	apl.notes = manyNotes()
	model := startedModel(t, apl.newCheckout(t, "storefront", longDocument()))
	plugintest.Press(t, model, "enter")

	plugintest.Send(t, model, tea.MouseMsg{X: 5, Y: 5, Button: tea.MouseButtonWheelDown, Action: tea.MouseActionPress})

	if lineWith(model, "Note number 001") == "" {
		t.Fatalf("the notes scrolled:\n%s", strings.Join(screenLines(model), "\n"))
	}
}

func TestDocumentScreenWrapsTheMarkdownToTheDocumentColumnWhenTheScreenGrowsWide(t *testing.T) {
	apl := installFakeApl(t, false)
	model := startedModel(t, apl.newCheckout(t, "storefront", doc{file: "plan/wide.md", kind: "plan", title: "Wide", updated: "2026-11-12", body: strings.Repeat("word ", 60) + "\n"}))
	plugintest.Resize(t, model, narrowScreen, 40)
	plugintest.Press(t, model, "enter")

	plugintest.Resize(t, model, wideScreen, 40)

	wrapped := 0
	for _, line := range screenLines(model) {
		if !strings.Contains(line, "word") {
			continue
		}
		wrapped++
		if before, _, _ := strings.Cut(line, "│"); lipgloss.Width(before) != wideScreen*2/3 {
			t.Fatalf("the document column is %d wide: %q", lipgloss.Width(before), line)
		}
	}
	if wrapped < 2 {
		t.Fatalf("the paragraph is on %d lines:\n%s", wrapped, strings.Join(screenLines(model), "\n"))
	}
}

func TestDocumentScreenWrapsTheNotesAgainWhenTheWidthChanges(t *testing.T) {
	selection := plugin.Selection{Row: Row{Repository: "storefront", Doc: Doc{File: "plan/a.md"}}}
	screen := newDocumentScreen(settings{}, selection)
	screen.Update(notesLoadedMessage{key: screen.row.Key(), notes: []note{{Author: "Avery Quinn", Text: strings.Repeat("wrapword ", 40)}}})

	wide := len(screen.noteLines(80))
	narrow := len(screen.noteLines(30))

	if narrow <= wide {
		t.Fatalf("a narrower panel wrapped into %d lines, a wider one into %d", narrow, wide)
	}
}
