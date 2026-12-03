package workflows

import (
	"fmt"
	"strings"
	"time"

	tea "github.com/charmbracelet/bubbletea"

	"github.com/ghmeier/pr-tui/internal/plugin"
	"github.com/ghmeier/pr-tui/internal/ui"
)

type jobsLoadedMessage struct {
	runURL string
	jobs   []Job
	err    error
}

// runScreen shows a run's jobs, and the steps of the job under the cursor.
type runScreen struct {
	provider Provider
	run      Run
	// selection is what the screen was opened from, and how it hands effects to the board.
	selection plugin.Selection
	loading   bool
	// failed is true when the last load of the jobs failed, so that the body says so once the
	// notice is gone.
	failed bool
	jobs   []Job
	cursor int
}

func newRunScreen(provider Provider, run Run, selection plugin.Selection) *runScreen {
	return &runScreen{provider: provider, run: run, selection: selection, loading: true}
}

func (screen *runScreen) Init() tea.Cmd {
	return screen.loadJobs()
}

func (screen *runScreen) loadJobs() tea.Cmd {
	run := screen.run
	return func() tea.Msg {
		jobs, err := screen.provider.Jobs(run)
		return jobsLoadedMessage{runURL: run.URL, jobs: jobs, err: err}
	}
}

// Update ignores messages about other runs, because screens are given every message that the
// host does not handle.
func (screen *runScreen) Update(message tea.Msg) (plugin.Screen, tea.Cmd) {
	switch message := message.(type) {
	case jobsLoadedMessage:
		if message.runURL != screen.run.URL {
			return screen, nil
		}
		screen.loading = false
		screen.failed = message.err != nil
		if message.err != nil {
			return screen, screen.selection.Run(plugin.Effect{Notice: "Failed: " + ui.FirstLine(message.err)})
		}
		screen.jobs = message.jobs
		screen.cursor = max(0, min(screen.cursor, len(screen.jobs)-1))
	case tea.MouseMsg:
		screen.moveCursor(ui.WheelStep(message))
	case tea.KeyMsg:
		return screen.handleKey(message.String())
	}
	return screen, nil
}

func (screen *runScreen) moveCursor(step int) {
	screen.cursor = max(0, min(screen.cursor+step, len(screen.jobs)-1))
}

func (screen *runScreen) handleKey(key string) (plugin.Screen, tea.Cmd) {
	switch key {
	case "esc", "q":
		return nil, nil
	case "up", "k":
		screen.moveCursor(-1)
	case "down", "j":
		screen.moveCursor(1)
	case "o":
		return screen, screen.selection.Run(openInBrowser(screen.urlToOpen()))
	case "r":
		screen.loading = true
		return screen, screen.loadJobs()
	}
	return screen, nil
}

// urlToOpen is the selected job's page, or the run's when there is no job to select.
func (screen *runScreen) urlToOpen() string {
	if screen.cursor < len(screen.jobs) && screen.jobs[screen.cursor].URL != "" {
		return screen.jobs[screen.cursor].URL
	}
	return screen.run.URL
}

// bodyLines lists the jobs with the steps of the selected one beneath it, and says which line
// the cursor is on.
func (screen *runScreen) bodyLines(now time.Time) (lines []string, cursorLine int) {
	for index, job := range screen.jobs {
		name := job.Name
		marker := "  "
		if index == screen.cursor {
			cursorLine = len(lines)
			marker = ui.CursorMarker + " "
			name = ui.BoldStyle.Render(name)
		}
		lines = append(lines, marker+job.Status.mark()+" "+name+durationSuffix(job.duration(now)))
		if index != screen.cursor {
			continue
		}
		for _, step := range job.Steps {
			lines = append(lines, "      "+step.Status.mark()+" "+step.Name+durationSuffix(step.duration(now)))
		}
	}
	return lines, cursorLine
}

func durationSuffix(duration time.Duration) string {
	if text := durationText(duration); text != "" {
		return ui.DimStyle.Render("  " + text)
	}
	return ""
}

func (screen *runScreen) Status() string {
	if len(screen.jobs) == 0 {
		return ""
	}
	return fmt.Sprintf("job %d of %d", screen.cursor+1, len(screen.jobs))
}

func (screen *runScreen) Help() []string {
	return []string{"↑/↓", "job", "o", "open", "r", "reload"}
}

// View scrolls so that the cursor stays on screen.
func (screen *runScreen) View(width, height int) string {
	now := time.Now()
	run := screen.run
	status := run.Status.mark() + " " + run.Status.name()
	if text := durationText(run.duration(now)); text != "" {
		status += " · " + text
	}
	header := ui.BoldStyle.Render(run.Repository.FullName()+"  "+run.Workflow) + "  " + status + "  " + run.Title

	rows := max(height-1, 1)
	var body []string
	switch {
	case screen.loading:
		body = []string{ui.DimStyle.Render("Loading jobs…")}
	case screen.failed:
		body = []string{ui.DimStyle.Render("Jobs failed to load.")}
	case len(screen.jobs) == 0:
		body = []string{ui.DimStyle.Render("This run has no jobs.")}
	default:
		lines, cursorLine := screen.bodyLines(now)
		first := max(0, min(cursorLine-rows/2, len(lines)-rows))
		body = lines[first:min(len(lines), first+rows)]
	}
	return strings.Join(append([]string{header}, body...), "\n")
}
