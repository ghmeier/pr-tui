package claude

import (
	"errors"
	"slices"
	"strings"
	"testing"

	"github.com/ghmeier/pr-tui/internal/plugin"
	"github.com/ghmeier/pr-tui/internal/shell"
)

const toolServerURL = "http://127.0.0.1:7341/mcp"

// stubClaude replaces the lookup of programs and the run of claude. The entry is what
// "claude mcp get prs" prints, or an error when it is nil.
func stubClaude(t *testing.T, installed bool, entry *string) (commands *[][]string) {
	t.Helper()
	originalRun, originalLookPath := shell.Run, shell.LookPath
	t.Cleanup(func() { shell.Run, shell.LookPath = originalRun, originalLookPath })
	shell.LookPath = func(program string) (string, error) {
		if !installed {
			return "", errors.New("not found")
		}
		return "/bin/" + program, nil
	}
	commands = &[][]string{}
	shell.Run = func(arguments ...string) ([]byte, error) {
		*commands = append(*commands, arguments)
		if entry == nil {
			return nil, errors.New("No MCP server found with name: prs.")
		}
		return []byte(*entry), nil
	}
	return commands
}

func runChecks(t *testing.T) []plugin.Finding {
	t.Helper()
	provider := newProvider()
	provider.settings.ToolServerURL = toolServerURL
	var findings []plugin.Finding
	for _, check := range provider.Checks() {
		findings = append(findings, check.Run()...)
	}
	return findings
}

func claudeEntry(url string) *string {
	entry := "prs:\n  Scope: User config (available in all your projects)\n  Status: Connected\n  Type: http\n  URL: " + url + "\n"
	return &entry
}

func TestChecksWarnWithTheAddCommandWhenClaudeCodeHasNoServerNamedPrs(t *testing.T) {
	commands := stubClaude(t, true, nil)

	findings := runChecks(t)

	last := findings[len(findings)-1]
	if last.Severity != plugin.Warning || !strings.Contains(last.Fix, "claude mcp add --transport http --scope user prs "+toolServerURL) {
		t.Fatalf("findings = %+v", findings)
	}
	if expected := []string{"claude", "mcp", "get", "prs"}; !slices.Equal((*commands)[0], expected) {
		t.Fatalf("command = %v, expected %v", (*commands)[0], expected)
	}
}

func TestChecksWarnWhenTheServerNamedPrsPointsAtAnotherAddress(t *testing.T) {
	stubClaude(t, true, claudeEntry("http://127.0.0.1:9999/mcp"))

	findings := runChecks(t)

	last := findings[len(findings)-1]
	if last.Severity != plugin.Warning || !strings.Contains(last.Fix, "claude mcp add --transport http --scope user prs "+toolServerURL) {
		t.Fatalf("findings = %+v", findings)
	}
}

func TestChecksPassWhenTheServerNamedPrsIsAtTheToolAddress(t *testing.T) {
	stubClaude(t, true, claudeEntry(toolServerURL))

	findings := runChecks(t)

	for _, finding := range findings {
		if finding.Severity != plugin.Passed {
			t.Fatalf("findings = %+v, expected every one to pass", findings)
		}
	}
}

func TestChecksReportClaudeMissingFromThePathAsAProblemWithoutAskingClaudeCode(t *testing.T) {
	commands := stubClaude(t, false, nil)

	findings := runChecks(t)

	if len(findings) != 1 || findings[0].Severity != plugin.Problem || len(*commands) != 0 {
		t.Fatalf("findings = %+v, commands = %v", findings, *commands)
	}
}

func TestAdviceSuggestsTheWatcherWhenClaudeIsOnThePathAndNothingWhenItIsNot(t *testing.T) {
	stubClaude(t, true, nil)
	found := suggestWatcher()
	stubClaude(t, false, nil)
	missing := suggestWatcher()

	if len(found) != 1 || found[0].Severity != plugin.Suggestion || !strings.Contains(found[0].Fix, "[mcp] address") {
		t.Fatalf("with claude: %+v", found)
	}
	if len(missing) != 0 {
		t.Fatalf("without claude: %+v", missing)
	}
}
