package pullrequests

import (
	"errors"
	"fmt"
	"os/exec"
	"path/filepath"
	"slices"
	"strings"

	tea "github.com/charmbracelet/bubbletea"

	"github.com/ghmeier/pr-tui/internal/plugin"
	"github.com/ghmeier/pr-tui/internal/shell"
)

func (board *pullRequestBoard) actions() []plugin.Action {
	actions := []plugin.Action{
		{Key: "enter", Label: "diff", Run: board.showDiff},
		{Key: "p", Label: "description", Run: board.showDescription},
		{Key: "o", Label: "open", Run: board.openInBrowser},
		{Key: "v", Label: board.editor.Name, Run: board.openInEditor},
		{Key: "d", LabelFor: draftLabel, Run: board.toggleDraft},
	}
	if board.reviewTeam != "" {
		actions = append(actions, plugin.Action{Key: "t", LabelFor: board.requestReviewLabel, Run: board.chooseReviewer})
	}
	return append(actions,
		plugin.Action{Key: "m", Label: "merge", Run: board.chooseMerge},
		plugin.Action{Key: "a", LabelFor: board.reviewLabel, Run: board.review},
	)
}

func draftLabel(row plugin.Row) string {
	if row.(Row).PullRequest.IsDraft {
		return "ready"
	}
	return "draft"
}

func (board *pullRequestBoard) requestReviewLabel(row plugin.Row) string {
	if len(board.reviewerOptions(row.(Row))) == 0 {
		return ""
	}
	return "request"
}

func (board *pullRequestBoard) teamOption() string {
	return board.reviewTeam + " (team)"
}

func (board *pullRequestBoard) reviewerOptions(row Row) []string {
	pr := row.PullRequest
	var options []string
	if !pr.requestsTeam(board.reviewTeam) {
		options = append(options, board.teamOption())
	}
	for _, member := range slices.Sorted(slices.Values(row.TeamMembers)) {
		isRequested := slices.ContainsFunc(pr.RequestedUsers, func(login string) bool { return strings.EqualFold(login, member) })
		if !strings.EqualFold(member, pr.Author) && !isRequested {
			options = append(options, member)
		}
	}
	return options
}

func (board *pullRequestBoard) reviewLabel(row plugin.Row) string {
	pending := board.reviews.count(row.(Row).PullRequest.URL)
	if pending == 0 {
		return "review"
	}
	return fmt.Sprintf("review (%d pending)", pending)
}

var screenActionKeys = []string{"d", "t", "m", "a"}

func (board *pullRequestBoard) screenActions() []plugin.Action {
	var offered []plugin.Action
	for _, action := range board.actions() {
		if slices.Contains(screenActionKeys, action.Key) {
			offered = append(offered, action)
		}
	}
	return offered
}

func (board *pullRequestBoard) screenActionHelp(selection plugin.Selection) []string {
	selection = selection.Latest()
	var keysAndLabels []string
	for _, action := range board.screenActions() {
		if label, _ := action.LabelOf(selection); label != "" {
			keysAndLabels = append(keysAndLabels, action.Key, label)
		}
	}
	return keysAndLabels
}

func (board *pullRequestBoard) runScreenAction(selection plugin.Selection, key string) (tea.Cmd, bool) {
	for _, action := range board.screenActions() {
		if action.Key == key {
			return selection.RunAction(key), true
		}
	}
	return nil, false
}

func pullRequestOf(selection plugin.Selection) PullRequest {
	return selection.Row.(Row).PullRequest
}

func (board *pullRequestBoard) showDiff(selection plugin.Selection) plugin.Effect {
	return plugin.Effect{Screen: board.newDiffScreen(selection)}
}

func (board *pullRequestBoard) showDescription(selection plugin.Selection) plugin.Effect {
	return plugin.Effect{Screen: board.newDescriptionScreen(selection)}
}

func (board *pullRequestBoard) openInBrowser(selection plugin.Selection) plugin.Effect {
	return plugin.Effect{Command: func() error {
		return shell.OpenURL(pullRequestOf(selection).URL)
	}}
}

func (board *pullRequestBoard) openInEditor(selection plugin.Selection) plugin.Effect {
	pr := pullRequestOf(selection)
	return plugin.Effect{
		Notice:  "Opening " + pr.Label() + " in " + board.editor.Name + "…",
		Command: func() error { return board.runEditor(pr) },
	}
}

func (board *pullRequestBoard) runEditor(pr PullRequest) error {
	files, _ := board.provider.ChangedFiles(pr)
	_, err := shell.RunUntilExit(pr.openInEditorCommand(board.editor.Command, board.settings.CloneRoot, files)...)
	if errors.Is(err, exec.ErrNotFound) {
		return errWorktrunkMissing
	}
	return err
}

var errWorktrunkMissing = errors.New("v needs worktrunk (wt), which is not installed: https://worktrunk.dev")

func (board *pullRequestBoard) toggleDraft(selection plugin.Selection) plugin.Effect {
	pr := pullRequestOf(selection)
	return plugin.Effect{
		Notice:     pr.toggleDraftNotice(),
		Command:    func() error { return board.provider.SetDraft(pr, !pr.IsDraft) },
		RefreshRow: selection.Row,
		After:      board.pollTimelineSoon(),
	}
}

const (
	mergeNowOption         = "merge now (squash)"
	enableAutoMergeOption  = "enable auto-merge (squash)"
	disableAutoMergeOption = "disable auto-merge"
)

func (board *pullRequestBoard) chooseMerge(selection plugin.Selection) plugin.Effect {
	pr := pullRequestOf(selection)
	autoMergeOption := enableAutoMergeOption
	if pr.AutoMerge {
		autoMergeOption = disableAutoMergeOption
	}
	return plugin.Effect{Choice: &plugin.Choice{
		Question: "Merge " + pr.Label(),
		Options: []plugin.ChoiceOption{
			{Key: "m", Label: mergeNowOption},
			{Key: "a", Label: autoMergeOption},
		},
		Pick: func(option string) plugin.Effect {
			if option == mergeNowOption {
				return board.mergeNow(selection)
			}
			return board.setAutoMerge(selection, option == enableAutoMergeOption)
		},
	}}
}

func (board *pullRequestBoard) afterMarkingReady(pr PullRequest, needed bool, command func() error) func() error {
	return func() error {
		if needed && pr.IsDraft {
			if err := board.provider.SetDraft(pr, false); err != nil {
				return err
			}
		}
		return command()
	}
}

// A draft cannot be merged, so it is marked ready first.
func (board *pullRequestBoard) mergeNow(selection plugin.Selection) plugin.Effect {
	pr := pullRequestOf(selection)
	return plugin.Effect{
		Confirm:    pr.mergeNowConfirmation(),
		Notice:     pr.mergeNowNotice(),
		Command:    board.afterMarkingReady(pr, true, func() error { return board.provider.Merge(pr) }),
		RefreshRow: selection.Row,
	}
}

// A draft cannot be set to merge automatically, so it is marked ready first.
func (board *pullRequestBoard) setAutoMerge(selection plugin.Selection, enabled bool) plugin.Effect {
	pr := pullRequestOf(selection)
	return plugin.Effect{
		Notice:     pr.autoMergeNotice(enabled),
		Command:    board.afterMarkingReady(pr, enabled, func() error { return board.provider.SetAutoMerge(pr, enabled) }),
		RefreshRow: selection.Row,
		After:      board.pollTimelineSoon(),
	}
}

func (board *pullRequestBoard) chooseReviewer(selection plugin.Selection) plugin.Effect {
	pr := pullRequestOf(selection)
	return plugin.Effect{Choice: &plugin.Choice{
		Question: "Request review on " + pr.Label() + " from",
		Options:  plugin.UnkeyedOptions(board.reviewerOptions(selection.Row.(Row))),
		Menu:     true,
		Pick: func(option string) plugin.Effect {
			if option == board.teamOption() {
				return board.requestReview(selection, Reviewer{Login: board.reviewTeam, Team: true})
			}
			return board.requestReview(selection, Reviewer{Login: option})
		},
	}}
}

func (board *pullRequestBoard) requestReview(selection plugin.Selection, reviewer Reviewer) plugin.Effect {
	pr := pullRequestOf(selection)
	return plugin.Effect{
		Notice:     pr.requestReviewNotice(reviewer.Login),
		Command:    board.afterMarkingReady(pr, true, func() error { return board.provider.RequestReview(pr, reviewer) }),
		RefreshRow: selection.Row,
		After:      board.pollTimelineSoon(),
	}
}

func (pr PullRequest) openInEditorCommand(editorCommand []string, cloneRoot string, files []string) []string {
	command := []string{
		"wt", "-C", filepath.Join(cloneRoot, pr.Repository.Name), "switch", fmt.Sprintf("pr:%d", pr.Number),
		// Worktrunk passes everything after "--" to the program given to -x, so the editor's own
		// arguments go there.
		"--no-cd", "-x", editorCommand[0], "--",
	}
	command = append(command, editorCommand[1:]...)
	command = append(command, ".")
	return append(command, files...)
}

func (pr PullRequest) toggleDraftNotice() string {
	if pr.IsDraft {
		return "Marking " + pr.Label() + " ready for review…"
	}
	return "Converting " + pr.Label() + " back to draft…"
}

func (pr PullRequest) mergeNowConfirmation() string {
	if pr.IsDraft {
		return "Merge " + pr.Label() + " now (squash)? It will be marked ready first. This cannot be undone."
	}
	return "Merge " + pr.Label() + " now (squash)? This cannot be undone."
}

func (pr PullRequest) mergeNowNotice() string {
	if pr.IsDraft {
		return "Marking " + pr.Label() + " ready and merging…"
	}
	return "Merging " + pr.Label() + "…"
}

func (pr PullRequest) autoMergeNotice(enabled bool) string {
	if enabled {
		if pr.IsDraft {
			return "Marking " + pr.Label() + " ready and enabling auto-merge…"
		}
		return "Enabling auto-merge on " + pr.Label() + "…"
	}
	return "Disabling auto-merge on " + pr.Label() + "…"
}

func (pr PullRequest) requestReviewNotice(reviewer string) string {
	if pr.IsDraft {
		return "Marking " + pr.Label() + " ready and requesting review from " + reviewer + "…"
	}
	return "Requesting review from " + reviewer + " on " + pr.Label() + "…"
}

func (board *pullRequestBoard) commandToOpenInEditor(selection plugin.Selection) tea.Cmd {
	pr := pullRequestOf(selection)
	return selection.Run(plugin.Effect{Command: func() error { return board.runEditor(pr) }})
}
