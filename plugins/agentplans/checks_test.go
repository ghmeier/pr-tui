package agentplans

import (
	"errors"
	"strings"
	"testing"

	"github.com/ghmeier/pr-tui/internal/plugin"
	"github.com/ghmeier/pr-tui/internal/shell"
)

// stubApl replaces the lookup of programs and the run of apl. The version is what "apl --version"
// prints, and a non-nil versionError is what it fails with.
func stubApl(t *testing.T, installed bool, version string, versionError error) {
	t.Helper()
	originalRun, originalLookPath := shell.Run, shell.LookPath
	t.Cleanup(func() { shell.Run, shell.LookPath = originalRun, originalLookPath })
	shell.LookPath = func(program string) (string, error) {
		if !installed {
			return "", errors.New("not found")
		}
		return "/bin/" + program, nil
	}
	shell.Run = func(arguments ...string) ([]byte, error) {
		if strings.Join(arguments, " ") != "apl --version" {
			return nil, errors.New("unexpected command " + strings.Join(arguments, " "))
		}
		return []byte(version + "\n"), versionError
	}
}

func runAplChecks() []plugin.Finding {
	var findings []plugin.Finding
	for _, check := range aplChecks() {
		findings = append(findings, check.Run()...)
	}
	return findings
}

func TestChecksReportAplMissingFromThePathAsAProblem(t *testing.T) {
	stubApl(t, false, "", nil)

	findings := runAplChecks()

	if len(findings) != 1 || findings[0].Severity != plugin.Problem || findings[0].Fix == "" {
		t.Fatalf("findings = %+v", findings)
	}
}

func TestChecksWarnWhenAplIsOlderThanTheStatusCommandNeeds(t *testing.T) {
	stubApl(t, true, "0.8.3", nil)

	findings := runAplChecks()

	last := findings[len(findings)-1]
	if last.Severity != plugin.Warning || !strings.Contains(last.Text, "0.8.3") || !strings.Contains(last.Fix, minimumNotesVersion.String()) {
		t.Fatalf("findings = %+v", findings)
	}
}

func TestChecksWarnThatNotesAreNotShownForAplBetweenTheStatusAndNotesVersions(t *testing.T) {
	stubApl(t, true, "0.10.4", nil)

	findings := runAplChecks()

	last := findings[len(findings)-1]
	if last.Severity != plugin.Warning || !strings.Contains(last.Text, "notes") || !strings.Contains(last.Fix, minimumNotesVersion.String()) {
		t.Fatalf("findings = %+v", findings)
	}
}

func TestChecksPassForAplThatShowsNotes(t *testing.T) {
	stubApl(t, true, "0.11.0", nil)

	for _, finding := range runAplChecks() {
		if finding.Severity != plugin.Passed {
			t.Fatalf("finding = %+v", finding)
		}
	}
}

func TestChecksPassForAVersionThatComparesAboveTheMinimumByNumberAndNotByText(t *testing.T) {
	stubApl(t, true, "apl 0.12.0", nil)

	findings := runAplChecks()

	for _, finding := range findings {
		if finding.Severity != plugin.Passed {
			t.Fatalf("findings = %+v", findings)
		}
	}
}

func TestChecksWarnInsteadOfFailingWhenTheVersionCannotBeRead(t *testing.T) {
	for name, stub := range map[string]func(*testing.T){
		"unparseable": func(t *testing.T) { stubApl(t, true, "unknown build", nil) },
		"failing":     func(t *testing.T) { stubApl(t, true, "", errors.New("unknown option '--version'")) },
	} {
		t.Run(name, func(t *testing.T) {
			stub(t)

			findings := runAplChecks()

			last := findings[len(findings)-1]
			if last.Severity != plugin.Warning {
				t.Errorf("findings = %+v", findings)
			}
		})
	}
}

func TestCheckoutChecksNameTheCheckoutWhoseListingFails(t *testing.T) {
	apl := installFakeApl(t, false)
	working := apl.newCheckout(t, "storefront")
	broken := checkoutIn(t, t.TempDir(), "warehouse")
	apl.listings[broken] = []byte("not json")
	loaded, err := loadSettingsFor(t, working, broken)
	if err != nil {
		t.Fatal(err)
	}

	findings := checkoutChecks(loaded)[0].Run()

	if len(findings) != 2 || findings[0].Severity != plugin.Passed || findings[1].Severity != plugin.Problem || !strings.Contains(findings[1].Text, "warehouse") {
		t.Fatalf("findings = %+v", findings)
	}
}
