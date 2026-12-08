package pullrequests

import (
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/ghmeier/pr-tui/internal/plugin"
	"github.com/ghmeier/pr-tui/internal/shell"
)

// setupReportOf writes the report of prs --setup for a configuration that enables only this plugin,
// with the fake provider and the given clone root.
func setupReportOf(t *testing.T, provider *fakeProvider, cloneRoot string) string {
	t.Helper()
	name := "fake-checks-" + t.Name()
	registerTestProvider(t, name, func(SectionDecoder) (Provider, error) { return provider, nil })
	path := filepath.Join(t.TempDir(), "config.toml")
	text := "plugins = [\"" + pluginName + "\"]\n[pull_requests]\nprovider = \"" + name + "\"\nclone_root = \"" + cloneRoot + "\"\n"
	if err := os.WriteFile(path, []byte(text), 0o600); err != nil {
		t.Fatal(err)
	}
	var report strings.Builder
	plugin.WriteSetup(&report, path, []plugin.Plugin{&pullRequestsPlugin{}})
	return report.String()
}

// withWorktrunk replaces the lookup of programs so that wt is found or not.
func withWorktrunk(t *testing.T, installed bool) {
	t.Helper()
	original := shell.LookPath
	t.Cleanup(func() { shell.LookPath = original })
	shell.LookPath = func(program string) (string, error) {
		if program == "wt" && !installed {
			return "", errors.New("not found")
		}
		return "/bin/" + program, nil
	}
}

func TestSetupWarnsOnceNamingEveryRepositoryWithoutAClone(t *testing.T) {
	withWorktrunk(t, true)
	provider := newFakeProvider()
	cloneRoot := t.TempDir()
	cloned, missing := provider.repositories[:2], provider.repositories[2:]
	for _, repository := range cloned {
		if err := os.Mkdir(filepath.Join(cloneRoot, repository.Name), 0o755); err != nil {
			t.Fatal(err)
		}
	}

	report := setupReportOf(t, provider, cloneRoot)

	if count := strings.Count(report, "clones of some repositories are missing"); count != 1 {
		t.Fatalf("the report has %d warnings about missing clones, expected one:\n%s", count, report)
	}
	for _, repository := range missing {
		if !strings.Contains(report, filepath.Join(cloneRoot, repository.Name)) {
			t.Fatalf("the report does not name the missing clone of %s:\n%s", repository.Name, report)
		}
	}
	for _, repository := range cloned {
		if strings.Contains(report, filepath.Join(cloneRoot, repository.Name)) {
			t.Fatalf("the report names the clone of %s, which exists:\n%s", repository.Name, report)
		}
	}
}

func TestSetupWarnsWhenWorktrunkIsNotOnThePath(t *testing.T) {
	withWorktrunk(t, false)

	report := setupReportOf(t, newFakeProvider(), t.TempDir())

	if !strings.Contains(report, "wt is not on the PATH, so the v key") {
		t.Fatalf("report:\n%s", report)
	}
}
