package agentplans

import (
	"cmp"
	"path/filepath"
	"slices"
	"strings"

	"github.com/ghmeier/pr-tui/internal/plugin"
	"github.com/ghmeier/pr-tui/internal/ui"
)

// notesBoardName is the name of the board whose pane lists the newest notes of every document.
const notesBoardName = pluginName + "_notes"

// recentNotesLimit is how many of the newest notes the board lists, and how many each checkout
// is asked for.
const recentNotesLimit = 100

// noteRow is a note as a row of the notes board, together with the row of the document it is
// about. The note's file is not the same as the document's, so the two are told apart by name.
type noteRow struct {
	Row
	note
}

func (row noteRow) Key() string { return row.Repository + "/" + row.Hash }

// notesBoard is the notes pane, which takes one third of the tab's width.
func notesBoard(settings settings) plugin.Board {
	return plugin.Board{
		Name:    notesBoardName,
		Title:   "Notes",
		Tab:     tabTitle,
		Weight:  1,
		RowNoun: "notes",
		Load:    settings.loadNotes,
		Columns: []plugin.Column{
			plugin.TextColumn("Time", 0, false, func(row plugin.Row) string { return row.(noteRow).Written.Local().Format("01-02 15:04") }),
			plugin.TextColumn("Document", 30, false, func(row plugin.Row) string { return row.(noteRow).Row.Doc.Title }),
			{Header: "Note", Wrap: true, Cell: func(row plugin.Row, _ any) []ui.Segment {
				return ui.PlainSegments(oneLine(row.(noteRow).Text))
			}},
		},
		Facets: []plugin.Facet{{
			Title:   "Repositories",
			Options: repositoryOptions(settings),
			Value:   func(row plugin.Row) string { return row.(noteRow).Repository },
		}},
		Actions: []plugin.Action{
			{Key: "enter", Label: "view", Run: func(selection plugin.Selection) plugin.Effect {
				return plugin.Effect{Screen: newDocumentScreen(settings, selection.Row.(noteRow).Row, selection)}
			}},
			{Key: "v", Label: settings.editor.Name, Run: func(selection plugin.Selection) plugin.Effect {
				return settings.openInEditor(selection.Row.(noteRow).Row)
			}},
		},
	}
}

// oneLine joins the lines of a note, so the cell wraps the text to its width instead of breaking it where the note did.
func oneLine(text string) string {
	return strings.Join(strings.Fields(text), " ")
}

// loadNotes runs on a background goroutine. It lists the newest notes across the checkouts
// without reading any document, so a note that names a document apl no longer lists still has a
// row.
func (settings settings) loadNotes() ([]plugin.Row, error) {
	var notes []noteRow
	for _, checkout := range settings.checkouts {
		found, err := checkout.noteRows()
		if err != nil {
			return nil, checkout.failure(err)
		}
		notes = append(notes, found...)
	}
	// The sort is stable because apl lists a checkout's notes newest first, and notes written in
	// the same second can only be told apart by that order.
	slices.SortStableFunc(notes, func(left, right noteRow) int {
		return cmp.Or(
			right.Written.Compare(left.Written),
			cmp.Compare(left.Repository, right.Repository),
		)
	})
	notes = notes[:min(len(notes), recentNotesLimit)]
	loaded := make([]plugin.Row, len(notes))
	for index, row := range notes {
		loaded[index] = row
	}
	return loaded, nil
}

// noteRows reads the checkout's newest notes and the listing of its documents.
func (checkout checkout) noteRows() ([]noteRow, error) {
	docs, err := checkout.docs()
	if err != nil {
		return nil, err
	}
	notes, err := notesIn(checkout.path, "", recentNotesLimit)
	if err != nil {
		return nil, err
	}
	docByFile := make(map[string]Doc, len(docs))
	for _, doc := range docs {
		docByFile[doc.File] = doc
	}
	rows := make([]noteRow, len(notes))
	for index, written := range notes {
		doc, listed := docByFile[written.File]
		if !listed {
			doc = Doc{File: written.File, Title: written.File}
		}
		rows[index] = noteRow{
			Row:  Row{Repository: checkout.name, Checkout: checkout.path, Path: filepath.Join(checkout.path, ".apl", written.File), Doc: doc},
			note: written,
		}
	}
	return rows, nil
}
