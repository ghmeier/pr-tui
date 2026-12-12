package agentplans

import (
	"fmt"
	"regexp"
	"slices"
	"strings"

	"github.com/ghmeier/pr-tui/internal/plugin"
	"github.com/ghmeier/pr-tui/internal/shell"
)

type aplVersion [3]int

var minimumStatusVersion = aplVersion{0, 9, 0}

var minimumNotesVersion = aplVersion{0, 11, 0}

func (version aplVersion) String() string {
	return fmt.Sprintf("%d.%d.%d", version[0], version[1], version[2])
}

func (version aplVersion) before(other aplVersion) bool {
	return slices.Compare(version[:], other[:]) < 0
}

var versionPattern = regexp.MustCompile(`\d+\.\d+\.\d+`)

func parseAplVersion(output string) (aplVersion, bool) {
	var version aplVersion
	_, err := fmt.Sscanf(versionPattern.FindString(output), "%d.%d.%d", &version[0], &version[1], &version[2])
	return version, err == nil
}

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
