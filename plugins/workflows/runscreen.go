package workflows

import (
	"fmt"
	"slices"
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
	// height is the height the screen was last drawn at.
	height int
	mouse  ui.LineMouse
}

func newRunScreen(provider Provider, run Run, selection plugin.Selection) *runScreen {
	return &runScreen{provider: provider, run: run, selection: selection, loading: true, height: 30}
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
		return screen, screen.handleMouse(message)
	case tea.KeyMsg:
		return screen.handleKey(message.String())
	}
	return screen, nil
}

func (screen *runScreen) moveCursor(step int) {
	screen.cursor = max(0, min(screen.cursor+step, len(screen.jobs)-1))
}

func (screen *runScreen) rows() int {
	return max(screen.height-1, 1)
}

// handleMouse moves the cursor with the wheel, and selects and copies lines with the left button.
// A press on another job's line moves the cursor to that job. That lays the lines out again
// around it, so the pointer is no longer over the line that was pressed, and the press starts no
// selection.
func (screen *runScreen) handleMouse(event tea.MouseMsg) tea.Cmd {
	if step := ui.WheelStep(event); step != 0 {
		screen.moveCursor(step)
		return nil
	}
	if screen.loading || screen.failed || len(screen.jobs) == 0 {
		return nil
	}
	lines, jobLines := screen.bodyLines(time.Now())
	first := screen.firstLine(len(lines), jobLines[screen.cursor])
	body := ui.Body{Top: ui.HeaderLines, Rows: screen.rows(), First: first, Count: len(lines)}
	pressedLine, onLine := body.LineAt(event.Y)
	isPress := event.Button == tea.MouseButtonLeft && event.Action == tea.MouseActionPress
	text, copied := screen.mouse.Handle(event, body, lines)
	if copied {
		return screen.selection.Run(plugin.Effect{Copy: text})
	}
	if job := slices.Index(jobLines, pressedLine); isPress && onLine && job >= 0 && job != screen.cursor {
		screen.cursor = job
		screen.mouse.Selection.Clear()
	}
	return nil
}

func (screen *runScreen) handleKey(key string) (plugin.Screen, tea.Cmd) {
	screen.mouse.Selection.Clear()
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

// headerRun is the run as its jobs show it once they have all finished, which is more recent
// than the run as it was when the screen opened: it has the worst conclusion of its jobs and ends
// when the last job did. The provider has no way to ask for one run, so the jobs are what a
// reload can learn from.
func (screen *runScreen) headerRun() Run {
	run := screen.run
	if len(screen.jobs) == 0 || slices.ContainsFunc(screen.jobs, func(job Job) bool { return !job.Status.finished() }) {
		return run
	}
	run.Status = RunStatusSkipped
	var lastEnd time.Time
	for _, job := range screen.jobs {
		if conclusionRank(job.Status) > conclusionRank(run.Status) {
			run.Status = job.Status
		}
		if job.CompletedAt.After(lastEnd) {
			lastEnd = job.CompletedAt
		}
	}
	if !lastEnd.IsZero() {
		run.UpdatedAt = lastEnd
	}
	return run
}

// conclusionRank orders how a run ended by how much a person needs to know: failed, then
// cancelled, then succeeded.
func conclusionRank(status RunStatus) int {
	switch status {
	case RunStatusFailed:
		return 3
	case RunStatusCancelled:
		return 2
	case RunStatusSucceeded:
		return 1
	}
	return 0
}

// urlToOpen is the selected job's page, or the run's when there is no job to select.
func (screen *runScreen) urlToOpen() string {
	if screen.cursor < len(screen.jobs) && screen.jobs[screen.cursor].URL != "" {
		return screen.jobs[screen.cursor].URL
	}
	return screen.run.URL
}

// bodyLines lists the jobs with the steps of the selected one beneath it, and says which line
// each job is on.
func (screen *runScreen) bodyLines(now time.Time) (lines []string, jobLines []int) {
	for index, job := range screen.jobs {
		name := job.Name
		marker := "  "
		jobLines = append(jobLines, len(lines))
		if index == screen.cursor {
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
	return lines, jobLines
}

// firstLine is the first line shown, which scrolls so that the cursor's line is in the middle of
// the rows when there are more lines than rows.
func (screen *runScreen) firstLine(lineCount, cursorLine int) int {
	return max(0, min(cursorLine-screen.rows()/2, lineCount-screen.rows()))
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
	screen.height = height
	now := time.Now()
	run := screen.headerRun()
	status := run.Status.mark() + " " + run.Status.name()
	if text := durationText(run.duration(now)); text != "" {
		status += " · " + text
	}
	header := ui.BoldStyle.Render(run.Repository.FullName()+"  "+run.Workflow) + "  " + status + "  " + run.Title

	rows := screen.rows()
	var body []string
	switch {
	case screen.loading:
		body = []string{ui.DimStyle.Render("Loading jobs…")}
	case screen.failed:
		body = []string{ui.DimStyle.Render("Jobs failed to load.")}
	case len(screen.jobs) == 0:
		body = []string{ui.DimStyle.Render("This run has no jobs.")}
	default:
		lines, jobLines := screen.bodyLines(now)
		first := screen.firstLine(len(lines), jobLines[screen.cursor])
		body = screen.mouse.Selection.Highlighted(lines[first:min(len(lines), first+rows)], first, width)
	}
	return strings.Join(append([]string{header}, body...), "\n")
}
