package claude

import (
	"errors"
	"strings"
	"testing"

	"github.com/ghmeier/pr-tui/internal/plugin"
	"github.com/ghmeier/pr-tui/internal/shell"
)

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

func TestChecksReportClaudeMissingFromThePathAsAProblem(t *testing.T) {
	withClaudeOnThePath(t, false)

	findings := provider{}.Checks()[0].Run()

	if len(findings) != 1 || findings[0].Severity != plugin.Problem || findings[0].Fix == "" {
		t.Fatalf("findings = %+v", findings)
	}
}

func TestAdviceSuggestsTheSessionsPluginWhenClaudeIsOnThePathAndNothingWhenItIsNot(t *testing.T) {
	withClaudeOnThePath(t, true)
	found := suggestAgentSessions()
	withClaudeOnThePath(t, false)
	missing := suggestAgentSessions()

	if len(found) != 1 || found[0].Severity != plugin.Suggestion || !strings.Contains(found[0].Fix, "agent_sessions") {
		t.Fatalf("with claude: %+v", found)
	}
	if len(missing) != 0 {
		t.Fatalf("without claude: %+v", missing)
	}
}
