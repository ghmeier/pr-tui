package github

import (
	"errors"
	"strings"
	"testing"

	"github.com/ghmeier/pr-tui/internal/plugin"
	"github.com/ghmeier/pr-tui/plugins/workflows"
)

func TestRepositoryChecksReportAnUnreadableRepositoryAsAProblemAndPassTheReadableOne(t *testing.T) {
	stub := stubShellWith(t, func(arguments []string) ([]byte, error) {
		if arguments[2] == "repos/"+billing.FullName() {
			return nil, errors.New("HTTP 404: Not Found")
		}
		return []byte(storefront.FullName() + "\n"), nil
	})

	checks := newProvider().RepositoryChecks([]workflows.Repository{storefront, billing})
	var findings []plugin.Finding
	for _, check := range checks {
		findings = append(findings, check.Run()...)
	}

	if len(findings) != 2 || findings[0].Severity != plugin.Problem || findings[1].Severity != plugin.Passed {
		t.Fatalf("findings = %+v, expected a problem, then a pass", findings)
	}
	if !strings.Contains(findings[0].Text, billing.FullName()) || !strings.Contains(findings[1].Text, storefront.FullName()) {
		t.Fatalf("findings = %+v", findings)
	}
	if len(stub.commands) != 2 {
		t.Fatalf("commands = %v, expected one read for each repository", stub.commands)
	}
}
