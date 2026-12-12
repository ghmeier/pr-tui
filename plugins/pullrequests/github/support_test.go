package github

import (
	"errors"
	"os"
	"reflect"
	"slices"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/ghmeier/pr-tui/internal/shell"
	"github.com/ghmeier/pr-tui/plugins/pullrequests"
)

const reviewTeamName = "engineering"

var (
	storefront = pullrequests.Repository{Owner: "acme", Name: "storefront"}
	partners   = pullrequests.Repository{Owner: "Partner", Name: "billing"}
)

var errorFromGh = errors.New("gh failed")

type stubbedGh struct {
	mutex      sync.Mutex
	commands   [][]string
	inputs     []string
	inputPaths []string
	respond    func(arguments []string) ([]byte, error)
}

func stubShell(t *testing.T, response string) *stubbedGh {
	t.Helper()
	return stubShellWith(t, func([]string) ([]byte, error) { return []byte(response), nil })
}

func stubShellWith(t *testing.T, respond func(arguments []string) ([]byte, error)) *stubbedGh {
	t.Helper()
	stub := &stubbedGh{respond: respond}
	original := shell.Run
	shell.Run = func(arguments ...string) ([]byte, error) {
		stub.mutex.Lock()
		if index := slices.Index(arguments, "--input"); index >= 0 {
			input, _ := os.ReadFile(arguments[index+1])
			stub.inputs = append(stub.inputs, string(input))
			stub.inputPaths = append(stub.inputPaths, arguments[index+1])
			stub.commands = append(stub.commands, arguments[:index])
			stub.mutex.Unlock()
			return stub.respond(arguments[:index])
		}
		stub.commands = append(stub.commands, arguments)
		stub.mutex.Unlock()
		return stub.respond(arguments)
	}
	t.Cleanup(func() { shell.Run = original })
	return stub
}

func (stub *stubbedGh) assertCommands(t *testing.T, expected ...[]string) {
	t.Helper()
	if !reflect.DeepEqual(stub.commands, expected) {
		t.Fatalf("commands = %v, expected %v", stub.commands, expected)
	}
}

func (stub *stubbedGh) assertCommandsInAnyOrder(t *testing.T, expected ...[]string) {
	t.Helper()
	remaining := slices.Clone(stub.commands)
	for _, command := range expected {
		index := slices.IndexFunc(remaining, func(seen []string) bool { return slices.Equal(seen, command) })
		if index < 0 {
			t.Fatalf("commands = %v, expected %v among them", stub.commands, command)
		}
		remaining = slices.Delete(remaining, index, index+1)
	}
	if len(remaining) > 0 {
		t.Fatalf("unexpected commands %v", remaining)
	}
}

func (stub *stubbedGh) assertInputs(t *testing.T, expected ...string) {
	t.Helper()
	if !reflect.DeepEqual(stub.inputs, expected) {
		t.Fatalf("inputs = %v, expected %v", stub.inputs, expected)
	}
	for _, path := range stub.inputPaths {
		if _, err := os.Stat(path); err == nil {
			t.Fatalf("the temporary file %s was left behind", path)
		}
	}
}

func providerFor(repositories ...pullrequests.Repository) *provider {
	return &provider{repositories: repositories, reviewTeam: reviewTeamName}
}

func fixturePullRequest(repository pullrequests.Repository) pullrequests.PullRequest {
	return pullrequests.PullRequest{
		Repository: repository, Number: 7, URL: "https://example.test/" + repository.Name + "/7",
		HeadCommit: "head-commit", UpdatedAt: time.Date(2026, 11, 10, 12, 0, 0, 0, time.UTC),
	}
}

func containsAll(text string, parts ...string) bool {
	for _, part := range parts {
		if !strings.Contains(text, part) {
			return false
		}
	}
	return true
}
