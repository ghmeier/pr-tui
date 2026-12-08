package claude

import (
	"errors"
	"strings"
	"testing"

	"github.com/ghmeier/pr-tui/internal/plugin"
	"github.com/ghmeier/pr-tui/internal/shell"
)

// withClaudeOnThePath replaces the lookup of programs so that claude is found or not.
func withClaudeOnThePath(t *testing.T, installed bool) {
	t.Helper()
	original := shell.LookPath
	t.Cleanup(func() { shell.LookPath = original })
	shell.LookPath = func(program string) (string, error) {
		if !installed {
			return "", errors.New("not found")
		}
		return "/bin/" + program, nil
	}
}

func runChecks(provider *provider) []plugin.Finding {
	var findings []plugin.Finding
	for _, check := range provider.Checks() {
		findings = append(findings, check.Run()...)
	}
	return findings
}

func TestChecksReportClaudeMissingFromThePathAsAProblemWithAFix(t *testing.T) {
	withClaudeOnThePath(t, false)

	findings := runChecks(newProvider())

	if len(findings) != 1 || findings[0].Severity != plugin.Problem || findings[0].Fix == "" {
		t.Fatalf("findings = %+v", findings)
	}
}

func TestChecksPassWhenClaudeIsOnThePath(t *testing.T) {
	withClaudeOnThePath(t, true)

	findings := runChecks(newProvider())

	if len(findings) != 1 || findings[0].Severity != plugin.Passed {
		t.Fatalf("findings = %+v", findings)
	}
}

func TestAdviceSuggestsTheWatcherWhenClaudeIsOnThePathAndNothingWhenItIsNot(t *testing.T) {
	withClaudeOnThePath(t, true)
	found := suggestWatcher()
	withClaudeOnThePath(t, false)
	missing := suggestWatcher()

	if len(found) != 1 || found[0].Severity != plugin.Suggestion || !strings.Contains(found[0].Fix, "[mcp] address") {
		t.Fatalf("with claude: %+v", found)
	}
	if len(missing) != 0 {
		t.Fatalf("without claude: %+v", missing)
	}
}
