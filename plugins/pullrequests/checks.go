package pullrequests

import (
	"fmt"
	"os"
	"path/filepath"
	"strings"

	"github.com/ghmeier/pr-tui/internal/plugin"
	"github.com/ghmeier/pr-tui/internal/shell"
)

// checks tests what the diff views and the checkout key need from the machine: the clones of the
// repositories, and wt to check out a branch.
func (board *pullRequestBoard) checks() []plugin.Check {
	return []plugin.Check{
		{Title: "[pull_requests] clone_root", Run: board.checkClones},
		{Title: "wt", Run: checkWorktrunk},
	}
}

// checkClones says whether clone_root exists and, when it does, which repositories have no clone
// under it. Without a clone, the v key and the whole-file views have nothing to read.
func (board *pullRequestBoard) checkClones() []plugin.Finding {
	cloneRoot := board.settings.CloneRoot
	if info, err := os.Stat(cloneRoot); err != nil || !info.IsDir() {
		return []plugin.Finding{{
			Severity: plugin.Warning,
			Text:     fmt.Sprintf("[pull_requests] clone_root %q is not a directory, so the v key and whole-file views cannot use clones.", cloneRoot),
			Fix:      "Set [pull_requests] clone_root to the directory that holds your clones, each in a directory named after its repository.",
		}}
	}
	var missing []string
	for _, repository := range board.provider.Repositories() {
		clone := filepath.Join(cloneRoot, repository.Name)
		if info, err := os.Stat(clone); err != nil || !info.IsDir() {
			missing = append(missing, clone)
		}
	}
	if len(missing) > 0 {
		return []plugin.Finding{{
			Severity: plugin.Warning,
			Text:     "The clones of some repositories are missing, so the v key and whole-file views cannot use them: " + strings.Join(missing, ", ") + ".",
			Fix:      "Clone each repository to the path shown, or set [pull_requests] clone_root to the directory that already holds the clones.",
		}}
	}
	return []plugin.Finding{{Severity: plugin.Passed, Text: fmt.Sprintf("[pull_requests] clone_root %q has a clone of every repository.", cloneRoot)}}
}

func checkWorktrunk() []plugin.Finding {
	if _, err := shell.LookPath("wt"); err != nil {
		return []plugin.Finding{{
			Severity: plugin.Warning,
			Text:     "wt is not on the PATH, so the v key cannot check out a branch.",
			Fix:      "Install worktrunk from https://worktrunk.dev.",
		}}
	}
	return []plugin.Finding{{Severity: plugin.Passed, Text: "wt is on the PATH."}}
}
