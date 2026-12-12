package agentplans

import (
	"encoding/json"
	"fmt"
	"strconv"
	"time"

	"github.com/ghmeier/pr-tui/internal/shell"
)

type note struct {
	Hash    string
	Doc     string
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
		notes[index] = note{Hash: entry.Hash, Doc: entry.Doc, Author: entry.Author, Written: entry.Date, Text: entry.Text}
	}
	return notes, nil
}
