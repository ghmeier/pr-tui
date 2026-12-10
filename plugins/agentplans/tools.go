package agentplans

import (
	"fmt"
	"os"

	"github.com/ghmeier/pr-tui/internal/plugin"
)

type readDocumentInput struct {
	Repository string `json:"repository" jsonschema:"the repository as the board shows it"`
	File       string `json:"file" jsonschema:"the file relative to .apl, such as plan/2026-12-10-x.md"`
}

// readDocumentTool lets an agent read a document that the board lists. Only listed documents can be
// read, so an agent cannot use it to read other files on the machine.
func readDocumentTool() plugin.Tool {
	return plugin.Tool{
		Name:        "read_document",
		Description: "Reads an apl document (a plan, research note, or handoff) that the agent plans board lists, by repository and file: its fields and its text without front matter.",
		Input:       readDocumentInput{},
		ReadOnly:    true,
		Run: func(call plugin.ToolCall) plugin.ToolResult {
			request := call.Arguments.(readDocumentInput)
			for _, listed := range call.Rows(BoardName) {
				row := listed.Row.(Row)
				if row.Repository == request.Repository && row.Doc.File == request.File {
					return plugin.ToolResult{Command: func() (any, error) { return readDocument(row) }}
				}
			}
			return plugin.ToolError(fmt.Errorf("the agent plans board lists no document %s in %s", request.File, request.Repository))
		},
	}
}

// documentContents is a document as an agent reads it.
type documentContents struct {
	Repository   string   `json:"repository"`
	File         string   `json:"file"`
	Type         string   `json:"type"`
	Title        string   `json:"title"`
	Status       string   `json:"status"`
	Tags         []string `json:"tags"`
	Author       string   `json:"author"`
	Updated      string   `json:"updated"`
	PullRequests []int    `json:"pull_requests"`
	Text         string   `json:"text"`
}

func readDocument(row Row) (any, error) {
	body, err := os.ReadFile(row.Path)
	if err != nil {
		return nil, fmt.Errorf("read %s in %s: %w", row.Doc.File, row.Repository, err)
	}
	return documentContents{
		Repository: row.Repository, File: row.Doc.File, Type: row.Doc.Type, Title: row.Doc.Title,
		Status: row.Doc.Status, Tags: append([]string{}, row.Doc.Tags...), Author: row.Doc.Author,
		Updated: row.Doc.Updated, PullRequests: append([]int{}, row.Doc.PullRequestNumbers...),
		Text: withoutFrontMatter(string(body)),
	}, nil
}
