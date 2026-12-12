package pullrequests

import (
	"slices"
	"strings"

	"github.com/ghmeier/pr-tui/internal/plugin"
)

type tier string

const (
	tierMyDrafts         tier = "my_drafts"
	tierMyAwaitingReview tier = "my_awaiting_review"
	tierMyReviewed       tier = "my_reviewed"
	tierReviewRequested  tier = "review_requested"
	tierOthers           tier = "others"
	tierOthersDrafts     tier = "others_drafts"
)

var allTiers = []tier{tierMyDrafts, tierMyAwaitingReview, tierMyReviewed, tierReviewRequested, tierOthers, tierOthersDrafts}

func TierNames() []string {
	names := make([]string, len(allTiers))
	for index, name := range allTiers {
		names[index] = string(name)
	}
	return names
}

func (row Row) InTier(name string) bool {
	return tier(name).matches(row)
}

func matchingTiers(row Row) []string {
	names := []string{}
	for _, candidate := range allTiers {
		if candidate.matches(row) {
			names = append(names, string(candidate))
		}
	}
	return names
}

func (settings boardSettings) agentsMayChange(row Row) bool {
	return slices.ContainsFunc(settings.AgentTiers, func(candidate tier) bool { return candidate.matches(row) })
}

func (candidate tier) matches(row Row) bool {
	pr := row.PullRequest
	mine := strings.EqualFold(pr.Author, row.Viewer)
	switch candidate {
	case tierMyDrafts:
		return mine && pr.IsDraft
	case tierMyAwaitingReview:
		return mine && !pr.IsDraft && pr.ReviewDecision == ReviewDecisionNone
	case tierMyReviewed:
		return mine && !pr.IsDraft && pr.ReviewDecision != ReviewDecisionNone
	case tierReviewRequested:
		return !mine && !pr.IsDraft && len(pr.RequestedUsers)+len(pr.RequestedTeams) > 0
	case tierOthers:
		return !mine && !pr.IsDraft
	case tierOthersDrafts:
		return !mine && pr.IsDraft
	}
	return false
}

func (settings boardSettings) tierName(row Row) string {
	for _, candidate := range settings.Order {
		if candidate.matches(row) {
			return string(candidate)
		}
	}
	return ""
}

func (settings boardSettings) section(row plugin.Row) int {
	pullRequestRow := row.(Row)
	position := slices.IndexFunc(settings.Order, func(candidate tier) bool { return candidate.matches(pullRequestRow) })
	if position < 0 {
		return len(settings.Order)
	}
	return position
}

func inStackOrder(rows []plugin.Row) []plugin.Row {
	type branch struct{ repository, name string }
	parentOf := make([]int, len(rows))
	owners := map[branch]int{}
	for index, row := range rows {
		pr := row.(Row).PullRequest
		if pr.HeadInAnotherRepository {
			continue
		}
		key := branch{pr.Repository.FullName(), pr.HeadBranch}
		if _, taken := owners[key]; !taken {
			owners[key] = index
		}
	}
	children := make([][]int, len(rows))
	for index, row := range rows {
		pr := row.(Row).PullRequest
		parentOf[index] = -1
		if parent, found := owners[branch{pr.Repository.FullName(), pr.BaseBranch}]; found && parent != index {
			parentOf[index] = parent
			children[parent] = append(children[parent], index)
		}
	}
	ordered := make([]plugin.Row, 0, len(rows))
	placed := make([]bool, len(rows))
	var place func(index int)
	place = func(index int) {
		placed[index] = true
		ordered = append(ordered, rows[index])
		for _, child := range children[index] {
			if !placed[child] {
				place(child)
			}
		}
	}
	for index := range rows {
		if parentOf[index] < 0 {
			place(index)
		}
	}
	for index := range rows {
		if !placed[index] {
			place(index)
		}
	}
	return ordered
}
