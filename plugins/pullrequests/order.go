package pullrequests

import (
	"slices"
	"strings"

	"github.com/ghmeier/pr-tui/internal/plugin"
)

// tier is a named group of pull requests that the order setting places on the board.
type tier string

const (
	tierMyDrafts         tier = "my_drafts"
	tierMyAwaitingReview tier = "my_awaiting_review"
	tierMyReviewed       tier = "my_reviewed"
	tierReviewRequested  tier = "review_requested"
	tierOthers           tier = "others"
	tierOthersDrafts     tier = "others_drafts"
)

// allTiers are the valid names, in the order the documentation lists them.
var allTiers = []tier{tierMyDrafts, tierMyAwaitingReview, tierMyReviewed, tierReviewRequested, tierOthers, tierOthersDrafts}

// TierNames are the names of the tiers, for settings of other plugins that list them.
func TierNames() []string {
	names := make([]string, len(allTiers))
	for index, name := range allTiers {
		names[index] = string(name)
	}
	return names
}

// InTier says whether the pull request is in the tier with the name, which is false for a name
// that is not a tier.
func (row Row) InTier(name string) bool {
	return tier(name).matches(row)
}

// matchingTiers are the names of every tier the row is in. Unlike the order, which gives each
// pull request one place, the tiers may overlap.
func matchingTiers(row Row) []string {
	names := []string{}
	for _, candidate := range allTiers {
		if candidate.matches(row) {
			names = append(names, string(candidate))
		}
	}
	return names
}

// agentsMayChange says whether the row is in any of the tiers agents may change.
func (settings boardSettings) agentsMayChange(row Row) bool {
	return slices.ContainsFunc(settings.AgentTiers, func(candidate tier) bool { return candidate.matches(row) })
}

// matches says whether the row belongs in the tier.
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

// tierName is the name of the first listed tier that matches the row, or empty when no order is
// set or none of its tiers fits.
func (settings boardSettings) tierName(row Row) string {
	for _, candidate := range settings.Order {
		if candidate.matches(row) {
			return string(candidate)
		}
	}
	return ""
}

// section is the index of the first listed tier that matches the row, and one past the last when
// none does, so that pull requests in no listed tier come last.
func (settings boardSettings) section(row plugin.Row) int {
	pullRequestRow := row.(Row)
	position := slices.IndexFunc(settings.Order, func(candidate tier) bool { return candidate.matches(pullRequestRow) })
	if position < 0 {
		return len(settings.Order)
	}
	return position
}

// inStackOrder puts each pull request whose base branch is the head branch of another open pull
// request in the same repository right after that pull request, so a stack reads parent first.
// A pull request from another repository's branch is never a parent, because its branch name may
// be the same as one here.
// Pull requests keep their given order otherwise, and a loop of bases leaves its members where
// they were.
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
	// Whatever is left is in a loop of bases, which has no parent to follow.
	for index := range rows {
		if !placed[index] {
			place(index)
		}
	}
	return ordered
}
