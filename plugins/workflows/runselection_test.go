package workflows

import (
	"strings"
	"testing"

	"github.com/ghmeier/pr-tui/internal/plugin"
	"github.com/ghmeier/pr-tui/internal/plugin/plugintest"
	"github.com/ghmeier/pr-tui/internal/ui"
)

// rowOf is the terminal row that shows the text.
func rowOf(t *testing.T, model *plugin.Model, text string) int {
	t.Helper()
	for row, line := range strings.Split(screen(model), "\n") {
		if strings.Contains(line, text) {
			return row
		}
	}
	t.Fatalf("nothing shows %q:\n%s", text, screen(model))
	return 0
}

// fixtureJobs are the jobs of the run that openedScreen shows.
func fixtureJobs(provider *fakeProvider) []Job {
	return provider.jobs[provider.runs[storefrontRepository][1].ID]
}

func TestDraggingOverRunLinesCopiesTheirText(t *testing.T) {
	copied := plugintest.ReplaceClipboard(t, nil)
	provider := newFakeProvider()
	jobs := fixtureJobs(provider)
	model := openedScreen(t, provider)
	shown := strings.Split(screen(model), "\n")
	from, to := rowOf(t, model, jobs[0].Name), rowOf(t, model, jobs[0].Steps[1].Name)

	plugintest.Drag(t, model, 0, from, 0, to)

	if expected := ui.SelectedText(shown[from : to+1]); len(*copied) != 1 || (*copied)[0] != expected {
		t.Fatalf("copied = %q, expected %q", *copied, expected)
	}
}

func TestDoubleClickingAStepLineCopiesThatLine(t *testing.T) {
	copied := plugintest.ReplaceClipboard(t, nil)
	plugintest.FreezeClock(t)
	provider := newFakeProvider()
	model := openedScreen(t, provider)
	shown := strings.Split(screen(model), "\n")
	row := rowOf(t, model, fixtureJobs(provider)[0].Steps[1].Name)

	plugintest.Click(t, model, 0, row)
	plugintest.Click(t, model, 0, row)

	if expected := ui.SelectedText(shown[row : row+1]); len(*copied) != 1 || (*copied)[0] != expected {
		t.Fatalf("copied = %q, expected %q", *copied, expected)
	}
}

func TestDoubleClickingAJobLineThatIsNotTheCursorJobCopiesThatJobLine(t *testing.T) {
	copied := plugintest.ReplaceClipboard(t, nil)
	plugintest.FreezeClock(t)
	provider := newFakeProvider()
	jobs := fixtureJobs(provider)
	model := openedScreen(t, provider)
	shown := strings.Split(screen(model), "\n")
	row := rowOf(t, model, jobs[1].Name)

	plugintest.Click(t, model, 0, row)
	plugintest.Click(t, model, 0, row)

	if expected := ui.SelectedText(shown[row : row+1]); len(*copied) != 1 || (*copied)[0] != expected {
		t.Fatalf("copied = %q, expected %q", *copied, expected)
	}
}

func TestDraggingFromAnotherJobLineMovesTheCursorWithoutSelecting(t *testing.T) {
	copied := plugintest.ReplaceClipboard(t, nil)
	provider := newFakeProvider()
	jobs := fixtureJobs(provider)
	model := openedScreen(t, provider)
	from := rowOf(t, model, jobs[1].Name)

	plugintest.Drag(t, model, 0, from, 0, from+1)

	assertShows(t, model, jobs[1].Steps[0].Name)
	if len(*copied) != 0 {
		t.Fatalf("copied = %q, expected nothing", *copied)
	}
}

func TestPressingAJobLineMovesTheCursorToThatJob(t *testing.T) {
	provider := newFakeProvider()
	jobs := fixtureJobs(provider)
	model := openedScreen(t, provider)

	plugintest.Click(t, model, 0, rowOf(t, model, jobs[1].Name))

	assertShows(t, model, jobs[1].Steps[0].Name)
	assertHides(t, model, jobs[0].Steps[0].Name)
}

func TestPressingAStepLineKeepsTheCursorOnItsJob(t *testing.T) {
	provider := newFakeProvider()
	jobs := fixtureJobs(provider)
	model := openedScreen(t, provider)

	plugintest.Click(t, model, 0, rowOf(t, model, jobs[0].Steps[0].Name))

	assertShows(t, model, jobs[0].Steps[0].Name)
	assertHides(t, model, jobs[1].Steps[0].Name)
}
