package github

import (
	"errors"
	"reflect"
	"strings"
	"sync"
	"testing"

	"github.com/ghmeier/pr-tui/internal/shell"
)

// stubbedCommands replaces git and gh so that no test reaches GitHub, and records every command
// line. gh answers per commit from responses; a commit missing from them fails.
type stubbedCommands struct {
	mutex     sync.Mutex
	remote    string
	responses map[string]string
	// failures is the error gh prints for a commit, in place of a response.
	failures map[string]string
	git      [][]string
	gh       [][]string
}

func stubCommands(t *testing.T, remote string, responses map[string]string) *stubbedCommands {
	t.Helper()
	stub := &stubbedCommands{remote: remote, responses: responses}
	originalRun, originalRunIn := shell.Run, shell.RunIn
	t.Cleanup(func() { shell.Run, shell.RunIn = originalRun, originalRunIn })
	shell.RunIn = func(directory string, arguments ...string) ([]byte, error) {
		stub.mutex.Lock()
		defer stub.mutex.Unlock()
		stub.git = append(stub.git, append([]string{directory}, arguments...))
		return []byte(stub.remote + "\n"), nil
	}
	shell.Run = func(arguments ...string) ([]byte, error) {
		stub.mutex.Lock()
		defer stub.mutex.Unlock()
		stub.gh = append(stub.gh, arguments)
		endpoint := arguments[2]
		commit := endpoint[strings.LastIndex(endpoint, "/")+1:]
		if failure, failed := stub.failures[commit]; failed {
			return nil, errors.New(failure)
		}
		response, answered := stub.responses[commit]
		if !answered {
			return nil, errors.New("gh failed")
		}
		return []byte(response + "\n"), nil
	}
	return stub
}

func TestLoginsAsksGitForTheRemoteInTheDirectoryAndGhForEachEmailsCommit(t *testing.T) {
	stub := stubCommands(t, "git@github.com:acme/storefront.git", map[string]string{"aaa": "ada-l", "bbb": "grace-h"})

	_, err := provider{}.Logins("/docs", map[string]string{"ada@example.test": "aaa", "grace@example.test": "bbb"})

	if err != nil {
		t.Fatal(err)
	}
	if expected := [][]string{{"/docs", "git", "remote", "get-url", "origin"}}; !reflect.DeepEqual(stub.git, expected) {
		t.Fatalf("git commands = %v, expected %v", stub.git, expected)
	}
	expected := [][]string{
		{"gh", "api", "repos/acme/storefront/commits/aaa", "--jq", ".author.login"},
		{"gh", "api", "repos/acme/storefront/commits/bbb", "--jq", ".author.login"},
	}
	if len(stub.gh) != len(expected) || !(reflect.DeepEqual(stub.gh, expected) || reflect.DeepEqual([][]string{stub.gh[1], stub.gh[0]}, expected)) {
		t.Fatalf("gh commands = %v, expected %v in any order", stub.gh, expected)
	}
}

func TestLoginsMapsEachEmailToTheLoginOfItsCommit(t *testing.T) {
	stubCommands(t, "git@github.com:acme/storefront.git", map[string]string{"aaa": "ada-l", "bbb": "grace-h"})

	logins, err := provider{}.Logins("/docs", map[string]string{"ada@example.test": "aaa", "grace@example.test": "bbb"})

	expected := map[string]string{"ada@example.test": "ada-l", "grace@example.test": "grace-h"}
	if err != nil || !reflect.DeepEqual(logins, expected) {
		t.Fatalf("logins = %v, error = %v, expected %v", logins, err, expected)
	}
}

func TestLoginsReadsTheOwnerAndNameFromEveryGitHubRemoteForm(t *testing.T) {
	remotes := []string{
		"git@github.com:acme/storefront.git",
		"git@github.com:acme/storefront",
		"https://github.com/acme/storefront.git",
		"https://github.com/acme/storefront",
		"ssh://git@github.com/acme/storefront.git",
	}
	for _, remote := range remotes {
		stub := stubCommands(t, remote, map[string]string{"aaa": "ada-l"})

		_, err := provider{}.Logins("/docs", map[string]string{"ada@example.test": "aaa"})

		expected := []string{"gh", "api", "repos/acme/storefront/commits/aaa", "--jq", ".author.login"}
		if err != nil || len(stub.gh) != 1 || !reflect.DeepEqual(stub.gh[0], expected) {
			t.Errorf("remote %q: gh commands = %v, error = %v, expected %v", remote, stub.gh, err, expected)
		}
	}
}

func TestLoginsFailsWithoutCallingGhWhenTheRemoteIsNotOnGitHub(t *testing.T) {
	stub := stubCommands(t, "git@gitlab.example.test:acme/storefront.git", nil)

	logins, err := provider{}.Logins("/docs", map[string]string{"ada@example.test": "aaa"})

	if err == nil || !strings.Contains(err.Error(), "gitlab.example.test") || logins != nil {
		t.Fatalf("logins = %v, error = %v", logins, err)
	}
	if len(stub.gh) != 0 {
		t.Fatalf("gh commands = %v, expected none", stub.gh)
	}
}

func TestLoginsLeavesOutAnEmailWhoseCommitHasANullOrEmptyLogin(t *testing.T) {
	stubCommands(t, "git@github.com:acme/storefront.git", map[string]string{"aaa": "ada-l", "bbb": "null", "ccc": ""})

	logins, err := provider{}.Logins("/docs", map[string]string{"ada@example.test": "aaa", "guest@example.test": "bbb", "empty@example.test": "ccc"})

	expected := map[string]string{"ada@example.test": "ada-l"}
	if err != nil || !reflect.DeepEqual(logins, expected) {
		t.Fatalf("logins = %v, error = %v, expected %v", logins, err, expected)
	}
}

func TestLoginsReturnsTheLoginsFoundBesideAnErrorWhenOneCallFails(t *testing.T) {
	stubCommands(t, "git@github.com:acme/storefront.git", map[string]string{"aaa": "ada-l", "ccc": "grace-h"})

	logins, err := provider{}.Logins("/docs", map[string]string{"ada@example.test": "aaa", "broken@example.test": "bbb", "grace@example.test": "ccc"})

	expected := map[string]string{"ada@example.test": "ada-l", "grace@example.test": "grace-h"}
	if !reflect.DeepEqual(logins, expected) {
		t.Fatalf("logins = %v, expected %v", logins, expected)
	}
	if err == nil || !strings.Contains(err.Error(), "bbb") {
		t.Fatalf("error = %v, expected one naming the failed commit", err)
	}
}

func TestLoginsTreatsAnUnknownCommitAsNoMatchInsteadOfAnError(t *testing.T) {
	for name, failure := range map[string]string{"not found": "gh: Not Found (HTTP 404)", "unprocessable": "gh: No commit found for SHA: bbb (HTTP 422)"} {
		stub := stubCommands(t, "git@github.com:acme/storefront.git", map[string]string{"aaa": "ada-l"})
		stub.failures = map[string]string{"bbb": failure}

		logins, err := provider{}.Logins("/docs", map[string]string{"ada@example.test": "aaa", "guest@example.test": "bbb"})

		expected := map[string]string{"ada@example.test": "ada-l"}
		if err != nil || !reflect.DeepEqual(logins, expected) {
			t.Errorf("%s: logins = %v, error = %v, expected %v and no error", name, logins, err, expected)
		}
	}
}

func TestLoginsStillFailsWhenGhFailsForAnotherReason(t *testing.T) {
	stub := stubCommands(t, "git@github.com:acme/storefront.git", nil)
	stub.failures = map[string]string{"bbb": "gh: Server Error (HTTP 502)"}

	_, err := provider{}.Logins("/docs", map[string]string{"guest@example.test": "bbb"})

	if err == nil {
		t.Fatal("expected an error")
	}
}
