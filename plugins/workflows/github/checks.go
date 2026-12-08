package github

import (
	"errors"
	"fmt"
	"os/exec"
	"strings"
	"sync"

	"github.com/ghmeier/pr-tui/internal/plugin"
	"github.com/ghmeier/pr-tui/internal/shell"
	"github.com/ghmeier/pr-tui/plugins/workflows"
)

func init() {
	workflows.RegisterAdvice(suggestWorkflows)
}

// RepositoryChecks is one check that reads every repository the plugin shows runs of.
func (*provider) RepositoryChecks(repositories []workflows.Repository) []plugin.Check {
	return []plugin.Check{{Title: "[workflows] repositories", Run: func() []plugin.Finding { return checkRepositories(repositories) }}}
}

// checkRepositories reads every repository at once. A gh that is not installed is one problem
// instead of one for each repository.
func checkRepositories(repositories []workflows.Repository) []plugin.Finding {
	failures := make([]error, len(repositories))
	var group sync.WaitGroup
	for index, repository := range repositories {
		group.Go(func() {
			_, failures[index] = shell.Run("gh", "api", "repos/"+repository.FullName(), "--jq", ".full_name")
		})
	}
	group.Wait()

	var findings []plugin.Finding
	var readable []string
	for index, repository := range repositories {
		switch {
		case failures[index] == nil:
			readable = append(readable, repository.FullName())
		case errors.Is(failures[index], exec.ErrNotFound):
			return []plugin.Finding{{
				Severity: plugin.Problem,
				Text:     "gh is not on the PATH, so no workflow runs can load.",
				Fix:      "Install the GitHub command-line tool from https://cli.github.com, then run: gh auth login",
			}}
		default:
			findings = append(findings, plugin.Finding{
				Severity: plugin.Problem,
				Text:     fmt.Sprintf("[workflows] repositories: gh cannot read %s: %v.", repository.FullName(), failures[index]),
				Fix:      "List only repositories that your gh login can read, each written as \"owner/name\", or run: gh auth login",
			})
		}
	}
	if len(readable) > 0 {
		findings = append(findings, plugin.Finding{Severity: plugin.Passed, Text: "[workflows] repositories: gh can read " + strings.Join(readable, ", ") + "."})
	}
	return findings
}

// suggestWorkflows offers the plugin to anyone whose gh is signed in.
func suggestWorkflows() []plugin.Finding {
	login, err := shell.Run("gh", "api", "user", "--jq", ".login")
	if err != nil {
		return nil
	}
	return []plugin.Finding{{
		Severity: plugin.Suggestion,
		Text:     fmt.Sprintf("gh is signed in as %s, so the workflows plugin could show GitHub Actions runs.", strings.TrimSpace(string(login))),
		Fix:      "Add \"workflows\" to plugins, and set [workflows] repositories to the repositories whose runs to show, each written as \"owner/name\".",
	}}
}
