package ui

import (
	"strings"
	"time"

	tea "github.com/charmbracelet/bubbletea"
	"github.com/charmbracelet/x/ansi"
)

// DoubleClickInterval is the longest time between two presses on the same spot that still
// counts as a double click.
const DoubleClickInterval = 500 * time.Millisecond

// Now is the clock that recognises double clicks. Tests replace it.
var Now = time.Now

// Clicks recognises a double click: a press on the same spot as the press before it, within
// DoubleClickInterval. A spot is any comparable value, such as a terminal row or a cell.
type Clicks struct {
	spot    any
	at      time.Time
	pressed bool
}

// Press records a press on the spot and reports whether it completes a double click. A third
// press does not count as another double click.
func (clicks *Clicks) Press(spot any) bool {
	now := Now()
	if clicks.pressed && clicks.spot == spot && now.Sub(clicks.at) <= DoubleClickInterval {
		*clicks = Clicks{}
		return true
	}
	*clicks = Clicks{spot: spot, at: now, pressed: true}
	return false
}

// LineSelection is the lines of a view that the pointer was pressed on and dragged over.
type LineSelection struct {
	// anchor is the line the button was pressed on, and end is the line the pointer is on now.
	anchor, end int
	// held is true while the button is still down.
	held bool
	// Shown is true from a press until the selection is cleared.
	Shown bool
}

// Press starts a selection on the line.
func (selection *LineSelection) Press(line int) {
	*selection = LineSelection{anchor: line, end: line, held: true, Shown: true}
}

// DragTo extends the selection to the line, while the button is held.
func (selection *LineSelection) DragTo(line int) {
	if selection.held {
		selection.end = line
	}
}

// Release ends the drag and reports whether the pointer left the line it was pressed on. A press
// and release on one line is a click, which selects nothing, so the selection is cleared.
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

// Clear drops the selection.
func (selection *LineSelection) Clear() {
	*selection = LineSelection{}
}

// Covers reports whether the line is selected.
func (selection LineSelection) Covers(line int) bool {
	return selection.Shown && line >= min(selection.anchor, selection.end) && line <= max(selection.anchor, selection.end)
}

// Range is the first and last selected line.
func (selection LineSelection) Range() (first, last int) {
	return min(selection.anchor, selection.end), max(selection.anchor, selection.end)
}

// Highlighted is the shown lines with the selected ones drawn as selected. The first is the index
// of the first shown line among all the lines.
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

// Highlight draws a line as selected: its plain text, padded to the width, in SelectedStyle.
func Highlight(line string, width int) string {
	return SelectedStyle.Render(Fit(ansi.Strip(line), width))
}

// SelectedText is the plain text of the lines: escape codes stripped, a leading cursor marker
// turned into a space so that marked lines stay aligned with the others, trailing spaces removed,
// and the indentation every non-blank line shares removed, joined by newlines.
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

// Body is where a view shows its lines: the terminal row of the first one, how many rows there
// are, the index of the first line shown, and how many lines there are. LineMouse.Handle takes
// the count from the lines it is given.
type Body struct {
	Top, Rows, First, Count int
}

// LineAt is the line shown at a terminal row, or false for a row outside the body or below its
// last line.
func (body Body) LineAt(y int) (line int, found bool) {
	row := y - body.Top
	if row < 0 || row >= body.Rows {
		return 0, false
	}
	line = body.First + row
	return line, line < body.Count
}

// NearestLine is the line shown nearest to a terminal row, which is how far a drag reaches when
// the pointer leaves the body.
func (body Body) NearestLine(y int) int {
	row := max(0, min(y-body.Top, body.Rows-1))
	return max(0, min(body.First+row, body.Count-1))
}

// HeaderLines is how many lines the screens that select lines draw above their body.
const HeaderLines = 1

// LineMouse turns the mouse events on a view's body into a selection of its lines and double
// clicks on them, for views that copy the plain text of what was selected.
type LineMouse struct {
	Selection LineSelection
	clicks    Clicks
	// clickedText is the text of the line under the latest press. A double click copies it because
	// pressing may lay the lines out again, so the second press can land on another line.
	clickedText string
}

// Handle applies a left-button event to the lines, which the body shows from its first line on,
// and returns their plain text to copy when the event ends a drag or completes a double click. A
// double click does not select anything.
func (mouse *LineMouse) Handle(event tea.MouseMsg, body Body, lines []string) (text string, copy bool) {
	body.Count = len(lines)
	switch {
	case event.Button == tea.MouseButtonLeft && event.Action == tea.MouseActionPress:
		if event.Y < body.Top || event.Y >= body.Top+body.Rows {
			return "", false
		}
		// The second press is judged by its row alone, because the first may have laid the lines
		// out again so that no line is under the pointer now.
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
			// The lines may have been laid out again, shorter, while the button was held.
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

// HandleScrolled is Handle for a screen whose lines scroll in the viewport below its header. The
// wheel scrolls the viewport and copies nothing.
func (mouse *LineMouse) HandleScrolled(event tea.MouseMsg, viewport *Viewport, rows int, lines []string) (text string, copy bool) {
	if scrolled := WheelScroll(event); scrolled != 0 {
		viewport.Offset += scrolled
		return "", false
	}
	return mouse.Handle(event, Body{Top: HeaderLines, Rows: rows, First: viewport.Offset}, lines)
}
