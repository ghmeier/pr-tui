package workflows

import (
	"fmt"
	"strings"
	"testing"
	"time"

	tea "github.com/charmbracelet/bubbletea"

	"github.com/ghmeier/pr-tui/internal/plugin"
	"github.com/ghmeier/pr-tui/internal/plugin/plugintest"
)

// openedScreen opens the screen of the newest run, which is the storefront deploy with two jobs.
func openedScreen(t *testing.T, provider *fakeProvider) *plugin.Model {
	t.Helper()
	model := startedModel(t, provider, "")
	plugintest.Press(t, model, "enter")
	return model
}

func TestRunScreenHeaderNamesTheRepositoryWorkflowAndTitle(t *testing.T) {
	provider := newFakeProvider()
	run := provider.runs[storefrontRepository][1]

	model := openedScreen(t, provider)

	header := strings.Split(screen(model), "\n")[0]
	for _, expected := range []string{run.Repository.FullName() + "  " + run.Workflow, run.Title} {
		if !strings.Contains(header, expected) {
			t.Fatalf("header = %q, expected it to contain %q", header, expected)
		}
	}
}

func TestRunScreenHeaderShowsTheRunAsTheProviderListsItWhenTheScreenOpens(t *testing.T) {
	provider := newFakeProvider()
	run := provider.runs[storefrontRepository][1]
	model := startedModel(t, provider, "")
	provider.changeRun(run.URL, func(run *Run) { run.Status = RunStatusSucceeded })

	plugintest.Press(t, model, "enter")

	header := strings.Split(screen(model), "\n")[0]
	if want := RunStatusSucceeded.mark() + " " + RunStatusSucceeded.name(); !strings.Contains(header, want) {
		t.Fatalf("header = %q, expected it to contain %q", header, want)
	}
}

func TestRunScreenHeaderShowsTheReloadedRunAfterTheReloadKey(t *testing.T) {
	provider := newFakeProvider()
	run := provider.runs[storefrontRepository][1]
	model := openedScreen(t, provider)
	assertShows(t, model, run.Status.mark()+" "+run.Status.name())
	provider.changeRun(run.URL, func(run *Run) { run.Status = RunStatusFailed })

	plugintest.Press(t, model, "r")

	header := strings.Split(screen(model), "\n")[0]
	if want := RunStatusFailed.mark() + " " + RunStatusFailed.name(); !strings.Contains(header, want) {
		t.Fatalf("header = %q, expected it to contain %q", header, want)
	}
}

func TestRunScreenHeaderKeepsTheRunWhenTheReloadFails(t *testing.T) {
	provider := newFakeProvider()
	run := provider.runs[storefrontRepository][1]
	model := openedScreen(t, provider)
	provider.changeRun(run.URL, func(run *Run) { run.Status = RunStatusFailed })
	provider.fail("Run", errorForTests)

	plugintest.Press(t, model, "r")

	assertShows(t, model, run.Status.mark()+" "+run.Status.name(), "Failed: provider failed")
}

func TestRunScreenListsEveryJobWithItsMarkAndDuration(t *testing.T) {
	provider := newFakeProvider()
	jobs := provider.jobs[provider.runs[storefrontRepository][1].ID]

	model := openedScreen(t, provider)

	if line := lineWith(model, jobs[0].Name); !strings.Contains(line, RunStatusSucceeded.mark()) || !strings.Contains(line, "1m32s") {
		t.Fatalf("the first job is drawn as %q", line)
	}
	if line := lineWith(model, jobs[1].Name); !strings.Contains(line, RunStatusFailed.mark()) || !strings.Contains(line, "12m") {
		t.Fatalf("the second job is drawn as %q", line)
	}
}

func TestRunScreenShowsTheStepsOfOnlyTheSelectedJob(t *testing.T) {
	provider := newFakeProvider()
	jobs := provider.jobs[provider.runs[storefrontRepository][1].ID]

	model := openedScreen(t, provider)

	for _, step := range jobs[0].Steps {
		if !strings.Contains(screen(model), step.Name) {
			t.Fatalf("the steps of the selected job do not include %q:%s", step.Name, describe(model))
		}
	}
	if strings.Contains(screen(model), jobs[1].Steps[0].Name) {
		t.Fatalf("the steps of the other job are shown:%s", describe(model))
	}
}

func TestMovingTheCursorShowsTheStepsOfTheJobItReaches(t *testing.T) {
	provider := newFakeProvider()
	jobs := provider.jobs[provider.runs[storefrontRepository][1].ID]

	model := openedScreen(t, provider)
	plugintest.Press(t, model, "j")

	assertShows(t, model, jobs[1].Steps[0].Name)
	assertHides(t, model, jobs[0].Steps[0].Name)

	plugintest.Press(t, model, "k")

	assertShows(t, model, jobs[0].Steps[0].Name)
	assertHides(t, model, jobs[1].Steps[0].Name)
}

func TestTheCursorStopsAtTheLastJob(t *testing.T) {
	provider := newFakeProvider()
	jobs := provider.jobs[provider.runs[storefrontRepository][1].ID]

	model := openedScreen(t, provider)
	plugintest.Press(t, model, "down", "down", "down")

	assertShows(t, model, jobs[1].Steps[0].Name)
}

func TestMouseWheelMovesTheJobCursorOneJobPerNotch(t *testing.T) {
	provider := newFakeProvider()
	jobs := provider.jobs[provider.runs[storefrontRepository][1].ID]
	model := openedScreen(t, provider)

	plugintest.Mouse(t, model, tea.MouseButtonWheelDown, tea.MouseActionPress)

	assertShows(t, model, jobs[1].Steps[0].Name)
	assertHides(t, model, jobs[0].Steps[0].Name)
}

func TestMouseWheelStopsAtTheLastJob(t *testing.T) {
	provider := newFakeProvider()
	jobs := provider.jobs[provider.runs[storefrontRepository][1].ID]
	model := openedScreen(t, provider)
	plugintest.Press(t, model, "down")

	plugintest.Mouse(t, model, tea.MouseButtonWheelDown, tea.MouseActionPress)

	assertShows(t, model, jobs[1].Steps[0].Name)
}

func TestOpenKeyOpensTheSelectedJobAndFallsBackToTheRun(t *testing.T) {
	calls := stubOpen(t)
	provider := newFakeProvider()
	run := provider.runs[storefrontRepository][1]
	jobs := provider.jobs[run.ID]

	model := openedScreen(t, provider)
	plugintest.Press(t, model, "j", "o")

	if len(*calls) != 1 || (*calls)[0][1] != jobs[1].URL {
		t.Fatalf("commands run = %v", *calls)
	}

	provider.jobs[run.ID] = nil
	plugintest.Press(t, model, "r", "o")

	if len(*calls) != 2 || (*calls)[1][1] != run.URL {
		t.Fatalf("commands run = %v", *calls)
	}
}

func TestReloadKeyAsksTheProviderForTheJobsAgain(t *testing.T) {
	provider := newFakeProvider()

	model := openedScreen(t, provider)
	before := provider.loadsOfJobs()
	plugintest.Press(t, model, "r")

	if before != 1 || provider.loadsOfJobs() != 2 {
		t.Fatalf("jobs were loaded %d times, then %d", before, provider.loadsOfJobs())
	}
}

func TestRunScreenShowsTheFirstLineOfAFailureToLoadTheJobs(t *testing.T) {
	provider := newFakeProvider()
	provider.fail("Jobs", errorForTests)

	model := openedScreen(t, provider)

	assertShows(t, model, "Failed: provider failed")
	assertHides(t, model, "second line", "Loading jobs")
}

func TestRunScreenBodySaysTheJobsFailedToLoadOnceTheNoticeIsGone(t *testing.T) {
	provider := newFakeProvider()
	provider.fail("Jobs", errorForTests)
	model := openedScreen(t, provider)

	plugintest.Press(t, model, "down")

	assertShows(t, model, "Jobs failed to load.")
	assertHides(t, model, "Failed: ")
}

func TestRunScreenStatusSaysWhichJobTheCursorIsOn(t *testing.T) {
	provider := newFakeProvider()
	jobs := provider.jobs[provider.runs[storefrontRepository][1].ID]
	model := openedScreen(t, provider)

	plugintest.Press(t, model, "down")

	assertShows(t, model, fmt.Sprintf("job 2 of %d", len(jobs)))
}

func TestRunScreenSaysWhenARunHasNoJobs(t *testing.T) {
	provider := newFakeProvider()

	model := startedModel(t, provider, "")
	plugintest.Press(t, model, "down", "enter")

	assertShows(t, model, "This run has no jobs.")
}

func TestRunScreenShowsAPlaceholderUntilTheJobsArrive(t *testing.T) {
	provider := newFakeProvider()
	run := provider.runs[storefrontRepository][1]
	opened := newRunScreen(provider, run, plugin.Selection{})

	view := opened.View(100, 20)

	if !strings.Contains(view, "Loading jobs") || strings.Contains(view, provider.jobs[run.ID][0].Name) {
		t.Fatalf("view = %q", view)
	}
}

func TestRunScreenIgnoresTheJobsOfAnotherRun(t *testing.T) {
	provider := newFakeProvider()
	run := provider.runs[storefrontRepository][1]
	opened := newRunScreen(provider, run, plugin.Selection{})

	opened.Update(runLoadedMessage{runURL: "https://example.test/other", jobs: provider.jobs[run.ID]})

	if !opened.loading || len(opened.jobs) != 0 {
		t.Fatalf("the screen took the jobs of another run: loading = %v, jobs = %v", opened.loading, opened.jobs)
	}
}

func TestRunScreenKeepsTheNewestLoadWhenAnOlderOneArrivesLater(t *testing.T) {
	provider := newFakeProvider()
	run := provider.runs[storefrontRepository][1]
	opened := newRunScreen(provider, run, plugin.Selection{})
	older := opened.load()().(runLoadedMessage)
	newer := opened.load()().(runLoadedMessage)
	older.jobs = []Job{{Name: "from the older load"}}
	newer.jobs = []Job{{Name: "from the newer load"}}

	opened.Update(newer)
	opened.Update(older)

	if len(opened.jobs) != 1 || opened.jobs[0].Name != newer.jobs[0].Name {
		t.Fatalf("jobs = %v, expected the newer load's", opened.jobs)
	}
}

func TestRunScreenStaysLoadingUntilTheNewestLoadArrives(t *testing.T) {
	provider := newFakeProvider()
	run := provider.runs[storefrontRepository][1]
	opened := newRunScreen(provider, run, plugin.Selection{})
	older := opened.load()().(runLoadedMessage)
	opened.load()

	opened.Update(older)

	if !opened.loading {
		t.Fatal("an older load ended the loading state of the newest")
	}
}

func TestEscapeAndQCloseTheRunScreen(t *testing.T) {
	for _, key := range []string{"esc", "q"} {
		t.Run(key, func(t *testing.T) {
			model := openedScreen(t, newFakeProvider())

			plugintest.Press(t, model, key)

			assertHides(t, model, "esc back")
		})
	}
}

func TestRunScreenScrollsToKeepTheCursorVisible(t *testing.T) {
	provider := newFakeProvider()
	run := provider.runs[storefrontRepository][1]
	var jobs []Job
	for _, name := range []string{"alpha", "bravo", "charlie", "delta", "echo", "foxtrot", "golf", "hotel"} {
		jobs = append(jobs, Job{Name: name, Status: RunStatusSucceeded, StartedAt: at(12, 0), CompletedAt: at(12, 0).Add(time.Minute)})
	}
	opened := newRunScreen(provider, run, plugin.Selection{})
	opened.Update(runLoadedMessage{runURL: run.URL, run: run, jobs: jobs})
	for range 7 {
		opened.Update(plugintest.KeyMessage("j"))
	}

	view := opened.View(100, 5)

	if !strings.Contains(view, "hotel") || strings.Contains(view, "alpha") {
		t.Fatalf("view = %q", view)
	}
}
