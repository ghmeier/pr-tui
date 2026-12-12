package agentplans

import (
	"fmt"
	"regexp"
	"slices"
	"strings"

	"github.com/ghmeier/pr-tui/internal/plugin"
	"github.com/ghmeier/pr-tui/internal/shell"
)

// aplVersion is a release of apl, compared field by field.
type aplVersion [3]int

// minimumStatusVersion is the first apl that can change a document's status. The rest of the board
// works with older versions.
var minimumStatusVersion = aplVersion{0, 9, 0}

// minimumNotesVersion is the first apl that records notes about a document, which the document
// screen shows beside it.
var minimumNotesVersion = aplVersion{0, 11, 0}

func (version aplVersion) String() string {
	return fmt.Sprintf("%d.%d.%d", version[0], version[1], version[2])
}

func (version aplVersion) before(other aplVersion) bool {
	return slices.Compare(version[:], other[:]) < 0
}

var versionPattern = regexp.MustCompile(`\d+\.\d+\.\d+`)

// parseAplVersion finds the first dotted version number in what "apl --version" printed, so a
// prefix or a suffix such as a pre-release tag does not matter.
func parseAplVersion(output string) (aplVersion, bool) {
	var version aplVersion
	_, err := fmt.Sscanf(versionPattern.FindString(output), "%d.%d.%d", &version[0], &version[1], &version[2])
	return version, err == nil
}

// aplChecks says whether apl is installed and recent enough to change a status and to show notes.
func aplChecks() []plugin.Check {
	return []plugin.Check{{Title: "apl", Run: func() []plugin.Finding {
		finding := plugin.ProgramFinding("apl", plugin.Finding{
			Severity: plugin.Problem,
			Text:     "apl is not on the PATH, so agent_plans cannot list any documents.",
			Fix:      "Install apl and make sure the apl command is on the PATH, or remove \"agent_plans\" from plugins.",
		})
		if finding.Severity != plugin.Passed {
			return []plugin.Finding{finding}
		}
		return []plugin.Finding{finding, aplVersionFinding()}
	}}}
}

func aplVersionFinding() plugin.Finding {
	upgrade := "Upgrade apl to " + minimumNotesVersion.String() + " or later."
	output, err := shell.Run("apl", "--version")
	if err != nil {
		return plugin.Finding{
			Severity: plugin.Warning,
			Text:     "apl --version failed, so its version is unknown and changing a status may not work: " + err.Error(),
			Fix:      upgrade,
		}
	}
	version, parsed := parseAplVersion(string(output))
	switch {
	case !parsed:
		return plugin.Finding{
			Severity: plugin.Warning,
			Text:     fmt.Sprintf("apl --version printed %q, which is not a version number, so changing a status may not work.", strings.TrimSpace(string(output))),
			Fix:      upgrade,
		}
	case version.before(minimumStatusVersion):
		return plugin.Finding{
			Severity: plugin.Warning,
			Text: fmt.Sprintf("apl %s is too old to change a document's status, which needs %s or later, and too old to show notes about documents, which needs %s or later.",
				version, minimumStatusVersion, minimumNotesVersion),
			Fix: upgrade,
		}
	case version.before(minimumNotesVersion):
		return plugin.Finding{
			Severity: plugin.Warning,
			Text:     fmt.Sprintf("apl %s is too old to show notes about documents, which needs %s or later.", version, minimumNotesVersion),
			Fix:      upgrade,
		}
	}
	return plugin.Finding{Severity: plugin.Passed, Text: fmt.Sprintf("apl %s can change a document's status and show notes about documents.", version)}
}

// checkoutChecks says whether apl can list the documents of each configured checkout. The board
// shows the checkouts that load and says nothing about one that does not, so this is where a
// failing checkout is named.
func checkoutChecks(settings settings) []plugin.Check {
	return []plugin.Check{{Title: "apl checkouts", Run: func() []plugin.Finding {
		var findings []plugin.Finding
		for _, checkout := range settings.checkouts {
			if _, err := checkout.docs(); err != nil {
				findings = append(findings, plugin.Finding{
					Severity: plugin.Problem,
					Text:     fmt.Sprintf("apl cannot list the documents of %s (%s): %v", checkout.name, checkout.path, err),
					Fix:      "Run apl ls in that directory to see the error, or remove it from [agent_plans] repositories.",
				})
				continue
			}
			findings = append(findings, plugin.Finding{Severity: plugin.Passed, Text: "apl lists the documents of " + checkout.name + "."})
		}
		return findings
	}}}
}
