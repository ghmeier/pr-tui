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

func readDocument(row Row) (any, error) {
	body, err := os.ReadFile(row.Path)
	if err != nil {
		return nil, fmt.Errorf("read %s in %s: %w", row.Doc.File, row.Repository, err)
	}
	tags := row.Doc.Tags
	if tags == nil {
		tags = []string{}
	}
	pullRequests := row.Doc.PullRequestNumbers
	if pullRequests == nil {
		pullRequests = []int{}
	}
	return map[string]any{
		"repository":    row.Repository,
		"file":          row.Doc.File,
		"type":          row.Doc.Type,
		"title":         row.Doc.Title,
		"status":        row.Doc.Status,
		"tags":          tags,
		"author":        row.Doc.Author,
		"updated":       row.Doc.Updated,
		"pull_requests": pullRequests,
		"text":          withoutFrontMatter(string(body)),
	}, nil
}
