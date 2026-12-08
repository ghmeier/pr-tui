package claude

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"github.com/ghmeier/pr-tui/internal/shell"
	"github.com/ghmeier/pr-tui/plugins/watcher"
)

// fakeShell stands in for claude. Each run answers with the next outcome, or with a plain success
// when none is left, and the command lines and prompts are kept.
type fakeShell struct {
	commands [][]string
	prompts  []string
	// directories are where each run was started, and cache is the cache directory they are under.
	directories []string
	cache       string
	outcomes    []outcome
}

type outcome struct {
	output string
	err    error
}

func installFakeShell(t *testing.T, outcomes ...outcome) *fakeShell {
	t.Helper()
	fake := &fakeShell{outcomes: outcomes, cache: t.TempDir()}
	originalRun, originalSessionID, originalCache := shell.RunInWithInputContext, newSessionID, cacheDirectory
	t.Cleanup(func() {
		shell.RunInWithInputContext, newSessionID, cacheDirectory = originalRun, originalSessionID, originalCache
	})
	cacheDirectory = func() (string, error) { return fake.cache, nil }
	issued := 0
	newSessionID = func() string {
		issued++
		return "session-" + string(rune('0'+issued))
	}
	shell.RunInWithInputContext = func(_ context.Context, directory, input string, arguments ...string) ([]byte, error) {
		fake.directories = append(fake.directories, directory)
		fake.prompts = append(fake.prompts, input)
		fake.commands = append(fake.commands, arguments)
		if len(fake.outcomes) == 0 {
			return []byte(`{"type":"result","is_error":false,"result":"ok"}`), nil
		}
		next := fake.outcomes[0]
		fake.outcomes = fake.outcomes[1:]
		return []byte(next.output), next.err
	}
	return fake
}

func newProvider() *provider {
	return &provider{settings: watcher.ProviderSettings{
		Model: "sonnet", Instructions: func() (string, error) { return "Watch the pull requests.", nil },
		ToolServerURL: "http://127.0.0.1:7341/mcp",
	}}
}

func TestWakePassesEffortOnlyWhenOneIsSet(t *testing.T) {
	fake := installFakeShell(t)
	without, with := newProvider(), newProvider()
	with.settings.Effort = "xhigh"

	without.Wake(context.Background(), "prompt")
	with.Wake(context.Background(), "prompt")

	withoutLine, withLine := strings.Join(fake.commands[0], " "), strings.Join(fake.commands[1], " ")
	if strings.Contains(withoutLine, "--effort") {
		t.Fatalf("command = %q", withoutLine)
	}
	if !strings.Contains(withLine, "--model sonnet --effort xhigh --setting-sources") {
		t.Fatalf("command = %q", withLine)
	}
}

func TestWakeAsksForTheInstructionsOnEveryTurnAndFailsWhenTheyCannotBeRead(t *testing.T) {
	fake := installFakeShell(t)
	provider := newProvider()
	text, failure := "first instructions", error(nil)
	provider.settings.Instructions = func() (string, error) { return text, failure }

	_, firstErr := provider.Wake(context.Background(), "first")
	text = "edited instructions"
	_, secondErr := provider.Wake(context.Background(), "second")
	failure = errors.New("instructions_file cannot be read")
	_, thirdErr := provider.Wake(context.Background(), "third")

	if firstErr != nil || secondErr != nil || thirdErr == nil || !strings.Contains(thirdErr.Error(), "cannot be read") {
		t.Fatalf("errors = %v, %v, %v", firstErr, secondErr, thirdErr)
	}
	if len(fake.commands) != 2 || !strings.HasSuffix(strings.Join(fake.commands[0], " "), "first instructions --name prs-watcher") ||
		!strings.Contains(strings.Join(fake.commands[1], " "), "edited instructions") {
		t.Fatalf("commands = %q", fake.commands)
	}
}

const success = `{"type":"result","is_error":false,"result":"Messaged the session."}`

func TestFirstWakeStartsAConversationAndLaterOnesResumeIt(t *testing.T) {
	fake := installFakeShell(t)
	provider := newProvider()

	_, firstErr := provider.Wake(context.Background(), "first prompt")
	_, secondErr := provider.Wake(context.Background(), "second prompt")

	if firstErr != nil || secondErr != nil {
		t.Fatalf("errors = %v and %v", firstErr, secondErr)
	}
	line := func(sessionFlag string) string {
		return "claude -p " + sessionFlag + " session-1 --model sonnet --setting-sources=project --strict-mcp-config " +
			`--mcp-config={"mcpServers":{"prs":{"type":"http","url":"http://127.0.0.1:7341/mcp"}}} ` +
			"--allowed-tools=mcp__prs --disallowed-tools=mcp__prs__reply --tools= --output-format stream-json --verbose --append-system-prompt Watch the pull requests. --name prs-watcher"
	}
	if len(fake.commands) != 2 || strings.Join(fake.commands[0], " ") != line("--session-id") || strings.Join(fake.commands[1], " ") != line("--resume") {
		t.Fatalf("commands = %q", fake.commands)
	}
	expectedDirectory := filepath.Join(fake.cache, "prs", "watcher")
	if info, err := os.Stat(expectedDirectory); err != nil || !info.IsDir() {
		t.Fatalf("the working directory %s was not made: %v", expectedDirectory, err)
	}
	if len(fake.directories) != 2 || fake.directories[0] != expectedDirectory || fake.directories[1] != expectedDirectory {
		t.Fatalf("directories = %q, expected %s for both", fake.directories, expectedDirectory)
	}
	if fake.prompts[0] != "first prompt" || fake.prompts[1] != "second prompt" {
		t.Fatalf("prompts = %q", fake.prompts)
	}
}

func TestWakeFailsWithoutRunningClaudeWhenThereIsNoCacheDirectory(t *testing.T) {
	fake := installFakeShell(t)
	cacheDirectory = func() (string, error) { return "", errors.New("no home directory") }

	_, err := newProvider().Wake(context.Background(), "prompt")

	if err == nil || !strings.Contains(err.Error(), "no home directory") || len(fake.commands) != 0 {
		t.Fatalf("error = %v, commands = %q", err, fake.commands)
	}
}

func TestWakeReturnsTheResultOfASuccessfulTurn(t *testing.T) {
	installFakeShell(t, outcome{output: success})

	reply, err := newProvider().Wake(context.Background(), "prompt")

	if err != nil || reply.Text != "Messaged the session." {
		t.Fatalf("reply = %q, error = %v", reply.Text, err)
	}
}

// stream is a shortened real stream: one call of a tool that answered, one that failed, and the
// lines of other types that the provider has to skip.
const stream = `{"type":"system","subtype":"init"}

not json at all
{"type":"assistant","message":{"content":[{"type":"tool_use","id":"toolu_01","name":"mcp__prs__list_pull_requests","input":{},"caller":{"type":"direct"}}]}}
{"type":"rate_limit_event"}
{"type":"user","message":{"content":[{"tool_use_id":"toolu_01","type":"tool_result","content":"[...]"}]}}
{"type":"assistant","message":{"content":[{"type":"thinking","thinking":"","signature":"x"}]}}
{"type":"assistant","message":{"content":[{"type":"tool_use","id":"toolu_02","name":"mcp__prs__enable_auto_merge","input":{"url": "https://github.com/acme/storefront/pull/1"}}]}}
{"type":"user","message":{"content":[{"tool_use_id":"toolu_02","type":"tool_result","content":"refused","is_error":true}]}}
{"type":"user","message":{"content":"a plain string"}}
{"type":"assistant","message":{"content":[{"type":"text","text":"Nothing to do"}]}}
{"type":"result","subtype":"success","is_error":false,"result":"Nothing to do"}
`

func TestWakeReturnsTheToolCallsInOrderWithTheNamesAndInputsTidied(t *testing.T) {
	installFakeShell(t, outcome{output: stream})

	reply, err := newProvider().Wake(context.Background(), "prompt")

	expected := []watcher.ToolUse{
		{Name: "list_pull_requests"},
		{Name: "enable_auto_merge", Input: `{"url":"https://github.com/acme/storefront/pull/1"}`, Failed: true},
	}
	if err != nil || reply.Text != "Nothing to do" || !slices.Equal(reply.ToolUses, expected) {
		t.Fatalf("reply = %+v, error = %v, expected tool uses %+v", reply, err, expected)
	}
}

func TestWakeFailsWhenTheStreamHasNoResultLine(t *testing.T) {
	installFakeShell(t, outcome{output: "{\"type\":\"system\",\"subtype\":\"init\"}\n{\"type\":\"assistant\",\"message\":{\"content\":[]}}"})

	_, err := newProvider().Wake(context.Background(), "prompt")

	if err == nil || !strings.Contains(err.Error(), "claude printed no result: ") || !strings.Contains(err.Error(), `"subtype":"init"`) {
		t.Fatalf("error = %v", err)
	}
}

func TestWakeFailsWithTheResultOfATurnThatReportsAnError(t *testing.T) {
	installFakeShell(t, outcome{output: `{"type":"result","is_error":true,"result":"Credit balance is too low"}`})

	_, err := newProvider().Wake(context.Background(), "prompt")

	if err == nil || err.Error() != "Credit balance is too low" {
		t.Fatalf("error = %v", err)
	}
}

func TestWakeFailsWhenClaudePrintsSomethingThatIsNotAResult(t *testing.T) {
	installFakeShell(t, outcome{output: "not json\nsecond line"})

	_, err := newProvider().Wake(context.Background(), "prompt")

	if err == nil || !strings.Contains(err.Error(), "claude printed no result: not json") || strings.Contains(err.Error(), "second line") {
		t.Fatalf("error = %v", err)
	}
}

func TestWakeFailsWithWhatClaudeSaidWhenItExitsWithAnError(t *testing.T) {
	installFakeShell(t, outcome{err: errors.New("Not logged in")})

	_, err := newProvider().Wake(context.Background(), "prompt")

	if err == nil || err.Error() != "Not logged in" {
		t.Fatalf("error = %v", err)
	}
}

func TestFailedTurnKeepsTheConversationForTheNextWake(t *testing.T) {
	fake := installFakeShell(t, outcome{output: success}, outcome{err: errors.New("network unreachable")})
	provider := newProvider()

	provider.Wake(context.Background(), "first")
	provider.Wake(context.Background(), "second, which fails")
	provider.Wake(context.Background(), "third")

	for index, expectedFlag := range []string{"--session-id", "--resume", "--resume"} {
		if fake.commands[index][2] != expectedFlag || fake.commands[index][3] != "session-1" {
			t.Fatalf("command %d = %q", index, fake.commands[index])
		}
	}
}

func TestWakeStartsANewConversationWhenResumingFindsNone(t *testing.T) {
	fake := installFakeShell(t, outcome{err: errors.New("fetch failed")},
		outcome{err: errors.New("No conversation found with session ID: session-1")}, outcome{output: success})
	provider := newProvider()

	provider.Wake(context.Background(), "first, which fails before anything is saved")
	reply, err := provider.Wake(context.Background(), "second")

	if err != nil || reply.Text != "Messaged the session." {
		t.Fatalf("reply = %q, error = %v", reply.Text, err)
	}
	if len(fake.commands) != 3 || fake.commands[2][2] != "--session-id" || fake.commands[2][3] != "session-2" || fake.prompts[2] != "second" {
		t.Fatalf("commands = %q, prompts = %q", fake.commands, fake.prompts)
	}
}
