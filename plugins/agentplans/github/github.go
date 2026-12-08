// Package github is the agent plans provider for GitHub. It is the only place in the agent plans
// plugin that runs gh or knows GitHub's remote addresses and response shapes.
package github

import (
	"errors"
	"fmt"
	"regexp"
	"slices"
	"strings"
	"sync"

	"github.com/ghmeier/pr-tui/internal/shell"
	"github.com/ghmeier/pr-tui/plugins/agentplans"
)

// concurrentLookups bounds the gh calls in flight, so that a first load of a docs branch with many
// authors does not start them all at once.
const concurrentLookups = 4

func init() {
	agentplans.RegisterProvider("github", func() (agentplans.Provider, error) { return provider{}, nil })
}

type provider struct{}

// remoteAddress matches the ssh and https forms of a repository on github.com.
var remoteAddress = regexp.MustCompile(`^(?:git@github\.com:|ssh://git@github\.com/|https://github\.com/)([^/]+)/([^/]+?)(?:\.git)?/?$`)

// repositoryOf reads the owner and name of the repository that the checkout's origin remote
// points to.
func repositoryOf(directory string) (string, error) {
	output, err := shell.RunIn(directory, "git", "remote", "get-url", "origin")
	if err != nil {
		return "", fmt.Errorf("cannot read the origin remote: %w", err)
	}
	remote := strings.TrimSpace(string(output))
	match := remoteAddress.FindStringSubmatch(remote)
	if match == nil {
		return "", fmt.Errorf("the origin remote %q is not a repository on github.com", remote)
	}
	return match[1] + "/" + match[2], nil
}

// isNoSuchCommit says whether gh failed because GitHub has no such commit in the repository, which
// is what it answers for a commit that was never pushed or a repository the login cannot see.
// Asking again would not change the answer, so it is no match rather than a failure. gh reports the
// status code only in its message.
func isNoSuchCommit(err error) bool {
	message := err.Error()
	return strings.Contains(message, "HTTP 404") || strings.Contains(message, "HTTP 422")
}

// Logins asks GitHub who authored each email's commit. A commit whose author GitHub cannot match
// to an account has a null login, and a commit GitHub does not have is answered with 404 or 422;
// neither is an error. A call that fails leaves only its own email unanswered, and the logins
// found by the other calls are returned beside the error.
func (provider) Logins(directory string, commitByEmail map[string]string) (map[string]string, error) {
	repository, err := repositoryOf(directory)
	if err != nil {
		return nil, err
	}
	emails := make([]string, 0, len(commitByEmail))
	for email := range commitByEmail {
		emails = append(emails, email)
	}
	slices.Sort(emails)

	var waiting sync.WaitGroup
	slots := make(chan struct{}, concurrentLookups)
	logins := make([]string, len(emails))
	failures := make([]error, len(emails))
	for index, email := range emails {
		waiting.Add(1)
		slots <- struct{}{}
		go func() {
			defer func() { <-slots; waiting.Done() }()
			output, err := shell.Run("gh", "api", "repos/"+repository+"/commits/"+commitByEmail[email], "--jq", ".author.login")
			if err != nil {
				if isNoSuchCommit(err) {
					return
				}
				failures[index] = fmt.Errorf("cannot look up the author of commit %s: %w", commitByEmail[email], err)
				return
			}
			login := strings.TrimSpace(string(output))
			if login != "null" {
				logins[index] = login
			}
		}()
	}
	waiting.Wait()
	loginByEmail := map[string]string{}
	for index, email := range emails {
		if logins[index] != "" {
			loginByEmail[email] = logins[index]
		}
	}
	return loginByEmail, errors.Join(failures...)
}
