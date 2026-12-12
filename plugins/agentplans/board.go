package agentplans

import (
	"fmt"
	"strings"

	"github.com/ghmeier/pr-tui/internal/plugin"
	"github.com/ghmeier/pr-tui/internal/ui"
)

// shownPullRequests is how many numbers the pull request cell spells out before it counts the
// rest.
const shownPullRequests = 3

// StatusColumn is the header of the Status column, which other plugins can add their own marks to
// by setting Column.Within to it.
const StatusColumn = "Status"

// noStatus is the facet value of a document that has no status.
const noStatus = "none"

// tabTitle is the title of the tab that the documents and the notes share.
const tabTitle = "Agent plans"

// repositoryOptions has one option for each configured checkout.
func repositoryOptions(settings settings) []plugin.FacetOption {
	options := make([]plugin.FacetOption, len(settings.checkouts))
	for index, checkout := range settings.checkouts {
		options[index] = plugin.FacetOption{Value: checkout.name, Label: checkout.name}
	}
	return options
}

// board is the documents pane, which takes two thirds of the tab's width.
func board(settings settings) plugin.Board {
	return plugin.Board{
		Name:    BoardName,
		Title:   "Documents",
		Tab:     tabTitle,
		Weight:  2,
		RowNoun: "docs",
		Load:    settings.load,
		Actions: []plugin.Action{
			{Key: "enter", Label: "view", Run: func(selection plugin.Selection) plugin.Effect {
				return plugin.Effect{Screen: newDocumentScreen(settings, selection.Row.(Row), selection)}
			}},
			{Key: "v", Label: settings.editor.Name, Run: func(selection plugin.Selection) plugin.Effect {
				return settings.openInEditor(selection.Row.(Row))
			}},
			{Key: statusKey, Label: "status", Run: func(selection plugin.Selection) plugin.Effect {
				return settings.chooseStatus(selection.Row.(Row))
			}},
		},
		Columns: []plugin.Column{
			plugin.TextColumn("Repository", 20, false, func(row plugin.Row) string { return row.(Row).Repository }),
			plugin.TextColumn("Type", 12, false, func(row plugin.Row) string { return row.(Row).Doc.Type }),
			plugin.TextColumn("Title", 0, true, func(row plugin.Row) string { return row.(Row).Doc.Title }),
			plugin.TextColumn("Author", 20, false, func(row plugin.Row) string { return row.(Row).Doc.Author }),
			plugin.TextColumn(StatusColumn, 12, false, func(row plugin.Row) string { return row.(Row).Doc.Status }),
			plugin.TextColumn("Tags", 30, false, func(row plugin.Row) string { return strings.Join(row.(Row).Doc.Tags, ", ") }),
			plugin.TextColumn("Updated", 0, false, func(row plugin.Row) string { return row.(Row).Doc.Updated }),
			{Header: "Pull requests", Cell: func(row plugin.Row, _ any) []ui.Segment {
				return pullRequestSegments(row.(Row).Doc.PullRequestNumbers)
			}},
		},
		Facets: []plugin.Facet{
			{
				Title:   "Repositories",
				Options: repositoryOptions(settings),
				Value:   func(row plugin.Row) string { return row.(Row).Repository },
			},
			{
				Title:           "Type",
				OptionsFromRows: true,
				Selected:        []string{"plan"},
				Value:           func(row plugin.Row) string { return row.(Row).Doc.Type },
			},
			{
				Title:           "Status",
				OptionsFromRows: true,
				Value: func(row plugin.Row) string {
					if status := row.(Row).Doc.Status; status != "" {
						return status
					}
					return noStatus
				},
			},
		},
	}
}

// pullRequestSegments spells out the largest numbers and counts the others.
func pullRequestSegments(numbers []int) []ui.Segment {
	shown := numbers[:min(len(numbers), shownPullRequests)]
	labels := make([]string, len(shown))
	for index, number := range shown {
		labels[index] = fmt.Sprintf("#%d", number)
	}
	segments := ui.PlainSegments(strings.Join(labels, " "))
	if rest := len(numbers) - len(shown); rest > 0 {
		segments = append(segments, ui.Segment{Text: fmt.Sprintf(" +%d", rest), Style: ui.DimStyle})
	}
	return segments
}
