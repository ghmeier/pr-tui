package pullrequests

import (
	"fmt"
	"slices"
	"strconv"
	"strings"

	"github.com/charmbracelet/lipgloss"

	"github.com/ghmeier/pr-tui/internal/plugin"
	"github.com/ghmeier/pr-tui/internal/ui"
)

var (
	viewerStyle     = lipgloss.NewStyle().Bold(true).Foreground(lipgloss.Color("3"))
	reviewTeamStyle = lipgloss.NewStyle().Bold(true).Foreground(lipgloss.Color("5"))
)

const (
	linesHeader = "Lines"
	StateColumn = "State"
)

func (pr PullRequest) awaitsReviewFrom(viewer, reviewTeam string) bool {
	if pr.Author == viewer {
		return false
	}
	return slices.Contains(pr.RequestedUsers, viewer) || pr.requestsTeam(reviewTeam)
}

func (pr PullRequest) requestsTeam(reviewTeam string) bool {
	return reviewTeam != "" && slices.Contains(pr.RequestedTeams, reviewTeam)
}

func headerLabel(pr PullRequest, selection plugin.Selection) string {
	label := ui.BoldStyle.Render(pr.Label())
	if marks := selection.Latest().Cell(StateColumn); len(marks) > 0 {
		label += "  " + ui.StyledText(marks)
	}
	return label
}

func (row Row) stateMarks(reviewTeam string, data any) string {
	pr := row.PullRequest
	var marks []string
	switch {
	case pr.IsDraft:
		marks = append(marks, "📝")
	case pr.ReviewDecision == ReviewDecisionApproved:
		marks = append(marks, "✅")
	case pr.ReviewDecision == ReviewDecisionChangesRequested:
		marks = append(marks, "❌")
	}
	if pr.awaitsReviewFrom(row.Viewer, reviewTeam) {
		marks = append(marks, "✋")
	}
	if pr.InMergeQueue {
		marks = append(marks, "♻️")
	}
	if pr.AutoMerge {
		marks = append(marks, "⏩")
	}
	if pr.HasConflicts {
		marks = append(marks, "💥")
	}
	state, loaded := data.(CIState)
	switch {
	case !loaded:
		marks = append(marks, "…")
	case state == CIStatePassing:
		marks = append(marks, "🟢")
	case state == CIStateFailing:
		marks = append(marks, "🔴")
	case state == CIStateRunning:
		marks = append(marks, "🟡")
	}
	return strings.Join(marks, " ")
}

func (row Row) reviewSegments(reviewTeam string) []ui.Segment {
	pr, viewer := row.PullRequest, row.Viewer
	var reviewers []ui.Segment
	if slices.Contains(pr.RequestedUsers, viewer) {
		reviewers = append(reviewers, ui.Segment{Text: "you", Style: viewerStyle})
	}
	if pr.requestsTeam(reviewTeam) {
		reviewers = append(reviewers, ui.Segment{Text: reviewTeam, Style: reviewTeamStyle})
	}
	for _, login := range pr.RequestedUsers {
		if login != viewer {
			reviewers = append(reviewers, ui.Segment{Text: login, Style: ui.DimStyle})
		}
	}
	for _, slug := range pr.RequestedTeams {
		if slug != reviewTeam {
			reviewers = append(reviewers, ui.Segment{Text: slug, Style: ui.DimStyle})
		}
	}
	var segments []ui.Segment
	for index, reviewer := range reviewers {
		if index > 0 {
			segments = append(segments, ui.Segment{Text: ", ", Style: ui.PlainStyle})
		}
		segments = append(segments, reviewer)
	}
	return segments
}

func lineCountCellSegments(data any) []ui.Segment {
	count, loaded := data.(LineCount)
	if !loaded {
		return []ui.Segment{{Text: "…", Style: ui.DimStyle}}
	}
	return lineCountSegments(count.Additions, count.Deletions)
}

func lineCountSegments(additions, deletions int) []ui.Segment {
	return []ui.Segment{
		{Text: fmt.Sprintf("+%d", additions), Style: ui.GreenStyle},
		{Text: " ", Style: ui.PlainStyle},
		{Text: fmt.Sprintf("−%d", deletions), Style: ui.RedStyle},
	}
}

func (pr PullRequest) age() string {
	return ui.AgeText(pr.UpdatedAt)
}

func (board *pullRequestBoard) columns() []plugin.Column {
	return []plugin.Column{
		{Header: "Repo", MaxWidth: 20, Cell: func(row plugin.Row, _ any) []ui.Segment {
			return ui.PlainSegments(row.(Row).PullRequest.Repository.Name)
		}},
		{Header: "#", Cell: func(row plugin.Row, _ any) []ui.Segment {
			return ui.PlainSegments(strconv.Itoa(row.(Row).PullRequest.Number))
		}},
		{Header: "Title", Flexible: true, Cell: func(row plugin.Row, _ any) []ui.Segment {
			return ui.PlainSegments(row.(Row).PullRequest.Title)
		}},
		{Header: "Branch", MaxWidth: 30, Cell: func(row plugin.Row, _ any) []ui.Segment {
			return ui.PlainSegments(row.(Row).PullRequest.HeadBranch)
		}},
		{Header: "Base", MaxWidth: 20, Cell: func(row plugin.Row, _ any) []ui.Segment {
			return ui.PlainSegments(row.(Row).PullRequest.BaseBranch)
		}},
		{Header: "Author", MaxWidth: 20, Cell: func(row plugin.Row, _ any) []ui.Segment {
			pr := row.(Row).PullRequest
			if pr.IsBot {
				return []ui.Segment{{Text: pr.Author, Style: ui.DimStyle}}
			}
			return ui.PlainSegments(pr.Author)
		}},
		{Header: linesHeader, Cell: func(_ plugin.Row, data any) []ui.Segment {
			return lineCountCellSegments(data)
		}, Load: board.loadLineCounts, Restore: plugin.RestoreValues[LineCount]},
		{Header: StateColumn, Cell: func(row plugin.Row, data any) []ui.Segment {
			return ui.PlainSegments(row.(Row).stateMarks(board.reviewTeam, data))
		}, Load: board.loadCIStates, Changes: ciStateChanges, Restore: plugin.RestoreValues[CIState]},
		{Header: "Review requested", MaxWidth: 30, Cell: func(row plugin.Row, _ any) []ui.Segment {
			return row.(Row).reviewSegments(board.reviewTeam)
		}},
		{Header: "Updated", Cell: func(row plugin.Row, _ any) []ui.Segment {
			return ui.PlainSegments(row.(Row).PullRequest.age())
		}},
	}
}

func (board *pullRequestBoard) loadLineCounts(rows []plugin.Row) []plugin.Fetch {
	return fetchPerRepository(board.provider, rows, Provider.LineCounts)
}

func (board *pullRequestBoard) loadCIStates(rows []plugin.Row) []plugin.Fetch {
	return fetchPerRepository(board.provider, rows, Provider.CIStates)
}

func fetchPerRepository[Value any](provider Provider, rows []plugin.Row, byURL func(Provider, Repository) (map[string]Value, error)) []plugin.Fetch {
	var sources []Repository
	for _, row := range rows {
		if source := row.(Row).PullRequest.Repository; !slices.Contains(sources, source) {
			sources = append(sources, source)
		}
	}
	var fetches []plugin.Fetch
	for _, source := range sources {
		fetches = append(fetches, func() (map[string]any, error) {
			found, err := byURL(provider, source)
			values := make(map[string]any, len(found))
			for url, value := range found {
				values[url] = value
			}
			return values, err
		})
	}
	return fetches
}
