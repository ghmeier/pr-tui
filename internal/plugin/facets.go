package plugin

import (
	"slices"
	"strconv"
	"strings"

	"github.com/ghmeier/pr-tui/internal/ui"
)

func clampCursor(cursor, count int) int { return max(min(cursor, count-1), 0) }

const numberKeyCount = 9

type facetState struct {
	facet        Facet
	selected     map[string]bool
	fixedOptions []FacetOption
}

func newFacetState(facet Facet) facetState {
	selected := map[string]bool{}
	switch {
	case len(facet.Selected) > 0:
		for _, value := range facet.Selected {
			selected[value] = true
		}
	case facet.Single:
		if len(facet.Options) > 0 {
			selected[facet.Options[0].Value] = true
		}
	default:
		for _, option := range facet.Options {
			selected[option.Value] = true
		}
	}
	return facetState{facet: facet, selected: selected, fixedOptions: facet.Options}
}

func (state *facetState) refreshOptionsFromRows(rows []Row) {
	if !state.facet.OptionsFromRows {
		return
	}
	options := slices.Clone(state.fixedOptions)
	known := map[string]bool{}
	for _, option := range options {
		known[option.Value] = true
	}
	var found []string
	for _, row := range rows {
		value := state.facet.Value(row)
		if !known[value] {
			known[value] = true
			found = append(found, value)
		}
	}
	slices.Sort(found)
	for _, value := range found {
		options = append(options, FacetOption{Value: value, Label: value})
		if _, seen := state.selected[value]; !seen {
			state.selected[value] = len(state.facet.Selected) == 0
		}
	}
	state.facet.Options = options
}

func (state facetState) matches(row Row) bool {
	return state.selected[state.facet.Value(row)]
}

func (state facetState) choose(value string) {
	if state.facet.Single {
		clear(state.selected)
		state.selected[value] = true
		return
	}
	state.selected[value] = !state.selected[value]
}

func (state facetState) cycle() {
	current := slices.IndexFunc(state.facet.Options, func(option FacetOption) bool { return state.selected[option.Value] })
	next := (current + 1) % len(state.facet.Options)
	state.choose(state.facet.Options[next].Value)
}

func (state facetState) mark(option FacetOption) string {
	if state.selected[option.Value] {
		return "● " + option.Label
	}
	return ui.DimStyle.Render("○ " + option.Label)
}

func (state facetState) summary() string {
	if state.facet.Single {
		var chosen []string
		for _, option := range state.facet.Options {
			if state.selected[option.Value] {
				chosen = append(chosen, option.Label)
			}
		}
		return state.facet.Title + ": " + ui.BoldStyle.Render(strings.Join(chosen, ", "))
	}
	parts := make([]string, len(state.facet.Options))
	for index, option := range state.facet.Options {
		parts[index] = state.mark(option)
	}
	return state.facet.Title + ": " + strings.Join(parts, "  ")
}

func facetSummary(facets []facetState) string {
	parts := make([]string, len(facets))
	for index, state := range facets {
		parts[index] = state.summary()
	}
	return strings.Join(parts, "    ")
}

func optionCount(facets []facetState) int {
	count := 0
	for _, state := range facets {
		count += len(state.facet.Options)
	}
	return count
}

func optionAt(facets []facetState, position int) (facetState, FacetOption, bool) {
	for _, state := range facets {
		if position < len(state.facet.Options) {
			return state, state.facet.Options[position], true
		}
		position -= len(state.facet.Options)
	}
	return facetState{}, FacetOption{}, false
}

func filterMenu(facets []facetState, cursor int, height int) string {
	lines := []string{ui.BoldStyle.Render("Filters")}
	cursorLine := 0
	position := 0
	for _, state := range facets {
		title := ui.BoldStyle.Render(state.facet.Title)
		if state.facet.CycleKey != "" {
			title += "  " + ui.KeyStyle.Render(state.facet.CycleKey) + " " + ui.DimStyle.Render("next")
		}
		lines = append(lines, "", title)
		for _, option := range state.facet.Options {
			marker, key := " ", " "
			if position == cursor {
				marker = ui.CursorMarker
				cursorLine = len(lines)
			}
			if position < numberKeyCount {
				key = ui.KeyStyle.Render(strconv.Itoa(position + 1))
			}
			lines = append(lines, marker+" "+key+"  "+state.mark(option))
			position++
		}
	}
	footer := []string{"", "  " + ui.HelpLine("↑/↓", "move", "space", "toggle", "esc", "close")}
	room := max(height-ui.MenuStyle.GetVerticalFrameSize()-len(footer), 1)
	if len(lines) > room {
		first := firstVisible(cursorLine, len(lines), room)
		lines = lines[first : first+room]
	}
	return ui.MenuStyle.Render(strings.Join(append(lines, footer...), "\n"))
}

func handleFilterKey(facets []facetState, cursor *int, key string) bool {
	switch key {
	case "up", "k":
		*cursor = max(*cursor-1, 0)
		return false
	case "down", "j":
		*cursor = clampCursor(*cursor+1, optionCount(facets))
		return false
	case " ":
		if state, option, found := optionAt(facets, *cursor); found {
			state.choose(option.Value)
		}
		return true
	}
	if number, err := strconv.Atoi(key); err == nil && number >= 1 && number <= min(numberKeyCount, optionCount(facets)) {
		state, option, _ := optionAt(facets, number-1)
		state.choose(option.Value)
		return true
	}
	changed := false
	for _, state := range facets {
		if state.facet.Single && state.facet.CycleKey == key && len(state.facet.Options) > 0 {
			state.cycle()
			changed = true
		}
	}
	return changed
}
