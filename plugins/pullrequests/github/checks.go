package github

import (
	"errors"
	"fmt"
	"os/exec"
	"slices"
	"strconv"
	"strings"
	"sync"

	"github.com/ghmeier/pr-tui/internal/plugin"
	"github.com/ghmeier/pr-tui/internal/shell"
)

// maximumCandidates is how many recently pushed repositories a fix offers to replace an
// unreadable one.
const maximumCandidates = 10

// Checks is one check, because the repositories and the team can only be tested once gh is known
// to be signed in.
func (github *provider) Checks() []plugin.Check {
	return []plugin.Check{{Title: "GitHub access", Run: github.checkAccess}}
}

func (github *provider) checkAccess() []plugin.Finding {
	login, err := shell.Run("gh", "api", "user", "--jq", ".login")
	if err != nil {
		return []plugin.Finding{signInProblem(err)}
	}
	findings := []plugin.Finding{{
		Severity: plugin.Passed,
		Text:     fmt.Sprintf("gh is signed in as %s.", strings.TrimSpace(string(login))),
	}}
	findings = append(findings, github.checkRepositories()...)
	if github.reviewTeam != "" {
		findings = append(findings, github.checkReviewTeams()...)
	}
	return findings
}

func signInProblem(err error) plugin.Finding {
	if errors.Is(err, exec.ErrNotFound) {
		return plugin.Finding{
			Severity: plugin.Problem,
			Text:     "gh is not on the PATH, so no pull requests can load.",
			Fix:      "Install the GitHub command-line tool from https://cli.github.com, then run: gh auth login",
		}
	}
	return plugin.Finding{
		Severity: plugin.Problem,
		Text:     fmt.Sprintf("gh is not signed in, so no pull requests can load: %v.", err),
		Fix:      "Run: gh auth login",
	}
}

// checkRepositories reads every configured repository at once. When any cannot be read, each
// one is a problem, and the fix names repositories the login pushed to lately, so that a
// placeholder can be replaced with a real one.
func (github *provider) checkRepositories() []plugin.Finding {
	failures := make([]error, len(github.repositories))
	var group sync.WaitGroup
	for index, repository := range github.repositories {
		group.Go(func() {
			_, failures[index] = shell.Run("gh", "api", "repos/"+repository.FullName(), "--jq", ".full_name")
		})
	}
	group.Wait()

	var readable []string
	var unreadable []plugin.Finding
	for index, repository := range github.repositories {
		if failures[index] == nil {
			readable = append(readable, repository.FullName())
			continue
		}
		unreadable = append(unreadable, plugin.Finding{
			Severity: plugin.Problem,
			Text:     fmt.Sprintf("[github] repositories: gh cannot read %s: %v.", repository.FullName(), failures[index]),
			Fix:      "List only repositories that your gh login can read, each written as \"owner/name\".",
		})
	}
	var findings []plugin.Finding
	if len(readable) > 0 {
		findings = append(findings, plugin.Finding{Severity: plugin.Passed, Text: "[github] repositories: gh can read " + strings.Join(readable, ", ") + "."})
	}
	if len(unreadable) == 0 {
		return findings
	}
	if candidates := recentRepositories(); len(candidates) > 0 {
		for index := range unreadable {
			unreadable[index].Fix += " Repositories you pushed to recently: " + strings.Join(candidates, ", ") + "."
		}
	}
	return append(unreadable, findings...)
}

// recentRepositories lists the repositories the login pushed to most recently, or nothing when
// they cannot be listed, because they only make a fix more helpful.
func recentRepositories() []string {
	output, err := shell.Run("gh", "api", "user/repos?sort=pushed&per_page="+strconv.Itoa(maximumCandidates), "--jq", ".[].full_name")
	if err != nil {
		return nil
	}
	var names []string
	for _, line := range strings.Split(string(output), "\n") {
		if name := strings.TrimSpace(line); name != "" {
			names = append(names, name)
		}
	}
	return names
}

// checkReviewTeams reads the team in the organization of each distinct owner of the configured
// repositories, because the board looks for its members in every one of them.
func (github *provider) checkReviewTeams() []plugin.Finding {
	var owners []string
	for _, repository := range github.repositories {
		if !slices.ContainsFunc(owners, func(owner string) bool { return strings.EqualFold(owner, repository.Owner) }) {
			owners = append(owners, repository.Owner)
		}
	}
	findings := make([]plugin.Finding, len(owners))
	for index, owner := range owners {
		findings[index] = github.checkReviewTeam(owner)
	}
	return findings
}

func (github *provider) checkReviewTeam(owner string) plugin.Finding {
	if _, err := shell.Run("gh", "api", "orgs/"+owner+"/teams/"+github.reviewTeam, "--jq", ".slug"); err != nil {
		return plugin.Finding{
			Severity: plugin.Warning,
			Text:     fmt.Sprintf("[github] review_team: gh cannot read the team %q in %s: %v.", github.reviewTeam, owner, err),
			Fix: fmt.Sprintf("Check that review_team is the team's slug as it appears in the team's address under github.com/orgs/%s/teams, "+
				"and run: gh auth refresh -s read:org", owner),
		}
	}
	return plugin.Finding{Severity: plugin.Passed, Text: fmt.Sprintf("[github] review_team: gh can read the team %q in %s.", github.reviewTeam, owner)}
}
