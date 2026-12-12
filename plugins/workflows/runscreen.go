package workflows

import (
	"errors"
	"fmt"
	"slices"
	"strings"
	"sync"
	"time"

	tea "github.com/charmbracelet/bubbletea"

	"github.com/ghmeier/pr-tui/internal/plugin"
	"github.com/ghmeier/pr-tui/internal/ui"
)

type runLoadedMessage struct {
	runURL   string
	sequence int
	run      Run
	jobs     []Job
	err      error
}

type runScreen struct {
	provider     Provider
	run          Run
	selection    plugin.Selection
	loading      bool
	loadsStarted int
	failed       bool
	jobs         []Job
	cursor       int
	height       int
	mouse        ui.LineMouse
}

func newRunScreen(provider Provider, run Run, selection plugin.Selection) *runScreen {
	return &runScreen{provider: provider, run: run, selection: selection, loading: true, height: 30}
}

func (screen *runScreen) Init() tea.Cmd {
	return screen.load()
}

func (screen *runScreen) load() tea.Cmd {
	run := screen.run
	screen.loadsStarted++
	sequence := screen.loadsStarted
	return func() tea.Msg {
		var jobs []Job
		var jobsErr error
		var group sync.WaitGroup
		group.Go(func() { jobs, jobsErr = screen.provider.Jobs(run) })
		current, runErr := screen.provider.Run(run)
		group.Wait()
		return runLoadedMessage{runURL: run.URL, sequence: sequence, run: current, jobs: jobs, err: errors.Join(runErr, jobsErr)}
	}
}

func (screen *runScreen) Update(message tea.Msg) (plugin.Screen, tea.Cmd) {
	switch message := message.(type) {
	case runLoadedMessage:
		if message.runURL != screen.run.URL || message.sequence != screen.loadsStarted {
			return screen, nil
		}
		screen.loading = false
		screen.failed = message.err != nil
		if message.err != nil {
			return screen, screen.selection.Run(plugin.Effect{Notice: "Failed: " + ui.FirstLine(message.err)})
		}
		screen.run = message.run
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
		return screen, screen.load()
	}
	return screen, nil
}

func (screen *runScreen) urlToOpen() string {
	if screen.cursor < len(screen.jobs) && screen.jobs[screen.cursor].URL != "" {
		return screen.jobs[screen.cursor].URL
	}
	return screen.run.URL
}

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

func (screen *runScreen) View(width, height int) string {
	screen.height = height
	now := time.Now()
	run := screen.run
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
