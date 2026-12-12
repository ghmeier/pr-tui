package agentplans

import (
	"encoding/json"
	"fmt"
	"strconv"
	"time"

	"github.com/ghmeier/pr-tui/internal/shell"
)

// note is a note that apl log recorded about a document.
type note struct {
	// Hash is the commit that holds the note, which stays the same across refreshes.
	Hash string
	// File is the document's file, relative to the checkout's .apl directory.
	File    string
	Author  string
	Written time.Time
	Text    string
}

type noteListing struct {
	Entries []struct {
		Hash   string    `json:"hash"`
		Date   time.Time `json:"date"`
		Author string    `json:"author"`
		Doc    string    `json:"doc"`
		Text   string    `json:"text"`
	} `json:"entries"`
}

// notesIn runs apl log in the checkout at directory. An empty doc lists the notes of every
// document. It may block, so it runs on a background goroutine.
func notesIn(directory, doc string, limit int) ([]note, error) {
	arguments := []string{"apl", "log"}
	if doc != "" {
		arguments = append(arguments, doc)
	}
	arguments = append(arguments, "--json", "-n", strconv.Itoa(limit))
	output, err := shell.RunIn(directory, arguments...)
	if err != nil {
		return nil, err
	}
	var parsed noteListing
	if err := json.Unmarshal(output, &parsed); err != nil {
		return nil, fmt.Errorf("cannot read the output of apl log: %w", err)
	}
	notes := make([]note, len(parsed.Entries))
	for index, entry := range parsed.Entries {
		notes[index] = note{Hash: entry.Hash, File: entry.Doc, Author: entry.Author, Written: entry.Date, Text: entry.Text}
	}
	return notes, nil
}
