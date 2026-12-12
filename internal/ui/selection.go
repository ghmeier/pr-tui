package ui

import (
	"strings"
	"time"

	tea "github.com/charmbracelet/bubbletea"
	"github.com/charmbracelet/x/ansi"
)

const DoubleClickInterval = 500 * time.Millisecond

var Now = time.Now

type Clicks struct {
	spot    any
	at      time.Time
	pressed bool
}

func (clicks *Clicks) Press(spot any) bool {
	now := Now()
	if clicks.pressed && clicks.spot == spot && now.Sub(clicks.at) <= DoubleClickInterval {
		*clicks = Clicks{}
		return true
	}
	*clicks = Clicks{spot: spot, at: now, pressed: true}
	return false
}

type LineSelection struct {
	anchor, end int
	held        bool
	Shown       bool
}

func (selection *LineSelection) Press(line int) {
	*selection = LineSelection{anchor: line, end: line, held: true, Shown: true}
}

func (selection *LineSelection) DragTo(line int) {
	if selection.held {
		selection.end = line
	}
}

func (selection *LineSelection) Release() (dragged bool) {
	if !selection.held {
		return false
	}
	selection.held = false
	if selection.anchor == selection.end {
		selection.Clear()
		return false
	}
	return true
}

func (selection *LineSelection) Clear() {
	*selection = LineSelection{}
}

func (selection LineSelection) Covers(line int) bool {
	return selection.Shown && line >= min(selection.anchor, selection.end) && line <= max(selection.anchor, selection.end)
}

func (selection LineSelection) Range() (first, last int) {
	return min(selection.anchor, selection.end), max(selection.anchor, selection.end)
}

func (selection LineSelection) Highlighted(shown []string, first, width int) []string {
	if !selection.Shown {
		return shown
	}
	highlighted := make([]string, len(shown))
	for index, line := range shown {
		highlighted[index] = line
		if selection.Covers(first + index) {
			highlighted[index] = Highlight(line, width)
		}
	}
	return highlighted
}

func Highlight(line string, width int) string {
	return SelectedStyle.Render(Fit(ansi.Strip(line), width))
}

func SelectedText(lines []string) string {
	plain := make([]string, len(lines))
	shared := -1
	for index, line := range lines {
		plain[index] = strings.TrimRight(replaceLeadingCursorGlyph(ansi.Strip(line)), " \t")
		if plain[index] == "" {
			continue
		}
		indentation := len(plain[index]) - len(strings.TrimLeft(plain[index], " \t"))
		if shared < 0 || indentation < shared {
			shared = indentation
		}
	}
	for index, line := range plain {
		plain[index] = line[min(max(shared, 0), len(line)):]
	}
	return strings.Join(plain, "\n")
}

func replaceLeadingCursorGlyph(plain string) string {
	if rest, found := strings.CutPrefix(plain, cursorGlyph); found {
		return " " + rest
	}
	return plain
}

type Body struct {
	Top, Rows, First, Count int
}

func (body Body) LineAt(y int) (line int, found bool) {
	row := y - body.Top
	if row < 0 || row >= body.Rows {
		return 0, false
	}
	line = body.First + row
	return line, line < body.Count
}

func (body Body) NearestLine(y int) int {
	row := max(0, min(y-body.Top, body.Rows-1))
	return max(0, min(body.First+row, body.Count-1))
}

const HeaderLines = 1

type LineMouse struct {
	Selection   LineSelection
	clicks      Clicks
	clickedText string
}

func (mouse *LineMouse) Handle(event tea.MouseMsg, body Body, lines []string) (text string, copy bool) {
	body.Count = len(lines)
	switch {
	case event.Button == tea.MouseButtonLeft && event.Action == tea.MouseActionPress:
		if event.Y < body.Top || event.Y >= body.Top+body.Rows {
			return "", false
		}
		if mouse.clicks.Press(event.Y) && mouse.clickedText != "" {
			mouse.Selection.Clear()
			return mouse.clickedText, true
		}
		line, found := body.LineAt(event.Y)
		if !found {
			mouse.clickedText = ""
			return "", false
		}
		mouse.clickedText = SelectedText(lines[line : line+1])
		mouse.Selection.Press(line)
	case event.Button == tea.MouseButtonLeft && event.Action == tea.MouseActionMotion:
		mouse.Selection.DragTo(body.NearestLine(event.Y))
	case event.Action == tea.MouseActionRelease:
		if mouse.Selection.Release() {
			first, last := mouse.Selection.Range()
			last = min(last, len(lines)-1)
			if first > last {
				return "", false
			}
			return SelectedText(lines[first : last+1]), true
		}
	}
	return "", false
}

func (mouse *LineMouse) HandleScrolled(event tea.MouseMsg, viewport *Viewport, rows int, lines []string) (text string, copy bool) {
	if scrolled := WheelScroll(event); scrolled != 0 {
		viewport.Offset += scrolled
		return "", false
	}
	return mouse.Handle(event, Body{Top: HeaderLines, Rows: rows, First: viewport.Offset}, lines)
}
