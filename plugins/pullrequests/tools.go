package pullrequests

import (
	"fmt"
	"strings"
	"time"

	"github.com/ghmeier/pr-tui/internal/plugin"
)

// tools are what an agent can do with the board. Marking a pull request ready and merging it are
// left out on purpose: they stay keys on the board, which are the person's to press.
func (board *pullRequestBoard) tools() []plugin.Tool {
	return []plugin.Tool{
		{
			Name:        "list_pull_requests",
			Description: "Lists the open pull requests on the board as the person sees them: repository, number, title, URL, author, whether the viewer is the author, draft, branches, review decision, conflict, auto-merge, requested reviewers, the tier the board order places it in (empty when no order is set), every tier it is in, whether agents may change it, and the text of every column's cell, such as CI and agent sessions.",
			ReadOnly:    true,
			Run:         board.listPullRequests,
		},
		{
			Name:        "pull_request_conversation",
			Description: "Reads a pull request's description, its conversation, and its review comments on the diff.",
			Input:       pullRequestInput{},
			ReadOnly:    true,
			Run:         board.readConversation,
		},
		{
			Name:        "enable_auto_merge",
			Description: "Turns on auto-merge, with a squash commit, for an open pull request. A draft is refused, because marking it ready is the person's decision.",
			Input:       pullRequestInput{},
			Run:         board.enableAutoMerge,
		},
	}
}

type pullRequestInput struct {
	URL string `json:"url" jsonschema:"the pull request's URL, as list_pull_requests reports it"`
}

// pullRequestSummary is one pull request in the list an agent reads.
type pullRequestSummary struct {
	Repository         string   `json:"repository"`
	Number             int      `json:"number"`
	Title              string   `json:"title"`
	URL                string   `json:"url"`
	Author             string   `json:"author"`
	ViewerIsAuthor     bool     `json:"viewer_is_author"`
	Draft              bool     `json:"draft"`
	HeadBranch         string   `json:"head_branch"`
	BaseBranch         string   `json:"base_branch"`
	ReviewDecision     string   `json:"review_decision"`
	Conflict           bool     `json:"conflict"`
	AutoMerge          bool     `json:"auto_merge"`
	InMergeQueue       bool     `json:"in_merge_queue"`
	RequestedReviewers []string `json:"requested_reviewers"`
	RequestedTeams     []string `json:"requested_teams"`
	Tier               string   `json:"tier"`
	// Tiers are every tier the pull request is in, which may be several or none.
	Tiers []string `json:"tiers"`
	// AgentsMayChange is whether [pull_requests] agent_tiers includes the pull request.
	AgentsMayChange bool              `json:"agents_may_change"`
	Cells           map[string]string `json:"cells"`
}

func (decision ReviewDecision) String() string {
	switch decision {
	case ReviewDecisionApproved:
		return "approved"
	case ReviewDecisionChangesRequested:
		return "changes_requested"
	}
	return "none"
}

func (board *pullRequestBoard) listPullRequests(call plugin.ToolCall) plugin.ToolResult {
	rows := call.Rows(BoardName)
	summaries := make([]pullRequestSummary, len(rows))
	for index, toolRow := range rows {
		row := toolRow.Row.(Row)
		pullRequest := row.PullRequest
		summaries[index] = pullRequestSummary{
			Repository: pullRequest.Repository.FullName(), Number: pullRequest.Number, Title: pullRequest.Title, URL: pullRequest.URL, Author: pullRequest.Author, ViewerIsAuthor: strings.EqualFold(pullRequest.Author, row.Viewer),
			Draft: pullRequest.IsDraft, HeadBranch: pullRequest.HeadBranch, BaseBranch: pullRequest.BaseBranch, ReviewDecision: pullRequest.ReviewDecision.String(),
			Conflict: pullRequest.HasConflicts, AutoMerge: pullRequest.AutoMerge, InMergeQueue: pullRequest.InMergeQueue,
			RequestedReviewers: nonNil(pullRequest.RequestedUsers), RequestedTeams: nonNil(pullRequest.RequestedTeams),
			Tier: board.settings.tierName(row), Tiers: matchingTiers(row), AgentsMayChange: row.AgentsMayChange, Cells: toolRow.Cells,
		}
	}
	return plugin.ToolResult{Value: summaries}
}

// nonNil makes an empty list read as [] rather than null.
func nonNil(values []string) []string {
	if values == nil {
		return []string{}
	}
	return values
}

// findRow is the row of the pull request on the board with the URL, or an error that names it.
func findRow(call plugin.ToolCall, url string) (Row, error) {
	for _, toolRow := range call.Rows(BoardName) {
		if row := toolRow.Row.(Row); row.PullRequest.URL == url {
			return row, nil
		}
	}
	return Row{}, fmt.Errorf("%q is not a pull request on the board; list_pull_requests has the open ones", url)
}

type conversationEntry struct {
	Author  string    `json:"author"`
	Body    string    `json:"body"`
	Created time.Time `json:"created"`
	// Review is the state of a submitted review, and empty for a plain comment.
	Review string `json:"review,omitempty"`
}

type reviewComment struct {
	ID        int64     `json:"id"`
	InReplyTo int64     `json:"in_reply_to,omitempty"`
	Path      string    `json:"path"`
	Line      int       `json:"line,omitempty"`
	Side      string    `json:"side,omitempty"`
	WholeFile bool      `json:"whole_file,omitempty"`
	Author    string    `json:"author"`
	Body      string    `json:"body"`
	Created   time.Time `json:"created"`
}

type conversation struct {
	Title        string              `json:"title"`
	Description  string              `json:"description"`
	Conversation []conversationEntry `json:"conversation"`
	Comments     []reviewComment     `json:"review_comments"`
}

func (state ReviewState) String() string {
	switch state {
	case ReviewStateApproved:
		return "approved"
	case ReviewStateChangesRequested:
		return "changes_requested"
	case ReviewStateCommented:
		return "commented"
	}
	return ""
}

func (board *pullRequestBoard) readConversation(call plugin.ToolCall) plugin.ToolResult {
	row, err := findRow(call, call.Arguments.(pullRequestInput).URL)
	if err != nil {
		return plugin.ToolError(err)
	}
	pullRequest := row.PullRequest
	return plugin.ToolResult{Command: func() (any, error) {
		description, err := board.provider.Description(pullRequest)
		if err != nil {
			return nil, err
		}
		entries, err := board.provider.Conversation(pullRequest)
		if err != nil {
			return nil, err
		}
		comments, err := board.provider.Comments(pullRequest)
		if err != nil {
			return nil, err
		}
		result := conversation{
			Title: description.Title, Description: description.Body,
			Conversation: make([]conversationEntry, len(entries)), Comments: make([]reviewComment, len(comments)),
		}
		for index, entry := range entries {
			result.Conversation[index] = conversationEntry{Author: entry.Author, Body: entry.Body, Created: entry.Created, Review: entry.Review.String()}
		}
		for index, comment := range comments {
			result.Comments[index] = reviewComment{
				ID: comment.ID, InReplyTo: comment.InReplyTo, Path: comment.Path, Line: comment.Line, WholeFile: comment.WholeFile,
				Author: comment.Author, Body: comment.Body, Created: comment.CreatedAt,
			}
			if comment.Line != 0 {
				result.Comments[index].Side = "new"
				if comment.Side == CommentSideOld {
					result.Comments[index].Side = "old"
				}
			}
		}
		return result, nil
	}}
}

func (board *pullRequestBoard) enableAutoMerge(call plugin.ToolCall) plugin.ToolResult {
	row, err := findRow(call, call.Arguments.(pullRequestInput).URL)
	if err != nil {
		return plugin.ToolError(err)
	}
	pullRequest := row.PullRequest
	if !row.AgentsMayChange {
		return plugin.ToolError(fmt.Errorf("%s is outside the tiers agents may change: [pull_requests] agent_tiers does not include it; nothing was changed", pullRequest.Label()))
	}
	if pullRequest.IsDraft {
		return plugin.ToolError(fmt.Errorf("%s is a draft, and marking it ready is the person's decision; nothing was changed", pullRequest.Label()))
	}
	return plugin.ToolResult{
		Refresh: true,
		After:   board.pollTimelineSoon(),
		Command: func() (any, error) {
			if err := board.provider.SetAutoMerge(pullRequest, true); err != nil {
				return nil, err
			}
			return map[string]any{"url": pullRequest.URL, "auto_merge": true}, nil
		},
	}
}
