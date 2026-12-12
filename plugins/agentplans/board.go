package agentplans

import (
	"fmt"
	"path/filepath"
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

func board(settings settings) plugin.Board {
	repositories := make([]plugin.FacetOption, len(settings.checkouts))
	for index, checkout := range settings.checkouts {
		repositories[index] = plugin.FacetOption{Value: checkout.name, Label: checkout.name}
	}
	return plugin.Board{
		Name:    BoardName,
		Title:   "Agent plans",
		RowNoun: "docs",
		Load:    settings.load,
		Restore: settings.restoreRows,
		Actions: []plugin.Action{
			{Key: "enter", Label: "view", Run: func(selection plugin.Selection) plugin.Effect {
				return plugin.Effect{Screen: newDocumentScreen(settings, selection)}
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
				Options: repositories,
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

// restoreRows decodes saved rows and points each at the checkout as it is configured now, because
// the paths in a saved row are those of the last session. A row whose repository is no longer
// configured is dropped.
func (settings settings) restoreRows(saved []byte) ([]plugin.Row, error) {
	restored, err := plugin.RestoreRows[Row](saved)
	if err != nil {
		return nil, err
	}
	rows := make([]plugin.Row, 0, len(restored))
	for _, saved := range restored {
		row := saved.(Row)
		checkout, found := settings.checkoutNamed(row.Repository)
		if !found {
			continue
		}
		row.Checkout = checkout.path
		row.Path = filepath.Join(checkout.path, ".apl", row.Doc.File)
		rows = append(rows, row)
	}
	return rows, nil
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
