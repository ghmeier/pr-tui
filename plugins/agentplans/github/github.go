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

const concurrentLookups = 4

func init() {
	agentplans.RegisterProvider("github", func() (agentplans.Provider, error) { return provider{}, nil })
}

type provider struct{}

var remoteAddress = regexp.MustCompile(`^(?:git@github\.com:|ssh://git@github\.com/|https://github\.com/)([^/]+)/([^/]+?)(?:\.git)?/?$`)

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

// GitHub answers 404 or 422 for a commit it does not have, such as one never pushed; gh puts the status only in its message.
func isNoSuchCommit(err error) bool {
	message := err.Error()
	return strings.Contains(message, "HTTP 404") || strings.Contains(message, "HTTP 422")
}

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
			// GitHub answers null when it cannot match the commit author to an account.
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
