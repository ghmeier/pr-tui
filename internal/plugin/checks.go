package plugin

import (
	"errors"
	"fmt"
	"io"
	"io/fs"
	"net"
	"os"
	"slices"
	"strings"
	"time"

	"github.com/ghmeier/pr-tui/internal/config"
	"github.com/ghmeier/pr-tui/internal/shell"
)

// Check tests something a plugin needs from the machine or an account, such as a command on the
// PATH or a repository the login can read. Only prs --setup runs checks.
type Check struct {
	Title string
	// Run runs on a background goroutine.
	Run func() []Finding
}

// Severity says how much a finding matters. A higher severity is listed first in the report.
type Severity int

const (
	Passed Severity = iota
	// Suggestion means nothing is wrong, but a setting or plugin would help on this machine.
	Suggestion
	// Warning means a feature will not work, but prs starts.
	Warning
	// Problem means prs will not start or its main board will not load.
	Problem
)

// Finding is one result of a check.
type Finding struct {
	Severity Severity
	// Text says what was found, naming the table and key when a setting is involved.
	Text string
	// Fix says what to change, in words an agent can act on. It is empty for Passed.
	Fix string
}

// Checker is a provider, or anything else a plugin sets up, that has checks for prs --setup.
type Checker interface {
	Checks() []Check
}

// Advising is a plugin that, while it is off, can look at the machine and suggest turning it on.
// Advice runs on a background goroutine, only for prs --setup.
type Advising interface {
	Advice() []Finding
}

// AdviceSources collects the advice that providers register for the plugin they belong to, so
// that each plugin with providers does not keep its own list.
type AdviceSources struct {
	sources []func() []Finding
}

// Register adds a function that looks at the machine and suggests turning the plugin on.
func (advice *AdviceSources) Register(source func() []Finding) {
	advice.sources = append(advice.sources, source)
}

// Advice is what every registered source suggests.
func (advice *AdviceSources) Advice() []Finding {
	var findings []Finding
	for _, source := range advice.sources {
		findings = append(findings, source()...)
	}
	return findings
}

// ProgramFinding says whether the program is on the PATH. It is the passed finding when it is, and
// the finding for a missing program otherwise, so each caller says what a missing program costs.
func ProgramFinding(program string, missing Finding) Finding {
	if _, err := shell.LookPath(program); err != nil {
		return missing
	}
	return Finding{Severity: Passed, Text: program + " is on the PATH."}
}

// Described is a plugin that can say what it adds and what it needs, for prs --setup's list of
// plugins that are off.
type Described interface {
	Description() string
}

// checkTimeLimit is how long a check may run before the report gives up on it. Tests shorten it.
var checkTimeLimit = 15 * time.Second

// listen is what the host's own check of [mcp] address asks of the machine. Tests replace it.
var listen = net.Listen

// recommendedMCPAddress is the address the report suggests when none is set.
const recommendedMCPAddress = "127.0.0.1:7341"

// AddCheck registers something for prs --setup to test.
func (host *Host) AddCheck(check Check) {
	host.checks = append(host.checks, check)
}

// AddChecksOf registers the checks of the value when it is a Checker, and does nothing when it is
// not, so a plugin can offer every provider it makes without asking what each one is.
func (host *Host) AddChecksOf(value any) {
	if checker, isChecker := value.(Checker); isChecker {
		for _, check := range checker.Checks() {
			host.AddCheck(check)
		}
	}
}

// addOwnChecks registers the checks of the settings the host itself reads.
func (host *Host) addOwnChecks() {
	editor := host.file.Editor
	host.AddCheck(Check{Title: "[editor] command", Run: func() []Finding {
		return []Finding{ExecutableFinding("[editor] command", editor.Command[0])}
	}})
	if len(editor.TextCommand) > 0 {
		host.AddCheck(Check{Title: "[editor] text_command", Run: func() []Finding {
			return []Finding{ExecutableFinding("[editor] text_command", editor.TextCommand[0])}
		}})
	}
	address := host.file.MCP.Address
	host.AddCheck(Check{Title: "[mcp] address", Run: func() []Finding { return mcpAddressFindings(address) }})
}

// ExecutableFinding says whether the executable that a setting names is on the PATH.
func ExecutableFinding(setting, executable string) Finding {
	if _, err := shell.LookPath(executable); err != nil {
		return Finding{
			Severity: Warning,
			Text:     fmt.Sprintf("%s runs %q, which is not on the PATH.", setting, executable),
			Fix:      fmt.Sprintf("Install %s, or set %s to a program that is installed.", executable, setting),
		}
	}
	return Finding{Severity: Passed, Text: fmt.Sprintf("%s runs %q, which is on the PATH.", setting, executable)}
}

func mcpAddressFindings(address string) []Finding {
	if address == "" {
		return []Finding{{
			Severity: Suggestion,
			Text:     "[mcp] address is not set, so agents cannot read the boards.",
			Fix: fmt.Sprintf("Set [mcp] address = %q, then run: claude mcp add --transport http --scope user prs http://%s/mcp",
				recommendedMCPAddress, recommendedMCPAddress),
		}}
	}
	listener, err := listen("tcp", address)
	if err != nil {
		return []Finding{{
			Severity: Warning,
			Text:     fmt.Sprintf("[mcp] address %q cannot be listened on: %v. A running prs may hold it.", address, err),
			Fix:      "Quit the other prs, or set [mcp] address to a port that is free.",
		}}
	}
	listener.Close()
	return []Finding{{Severity: Passed, Text: fmt.Sprintf("[mcp] address %q is free to serve on.", address)}}
}

// adviceChecks are the advice of every plugin that is off, as checks, so that it runs with the
// others and under the same time limit.
func (host *Host) adviceChecks() []Check {
	var checks []Check
	for _, available := range host.available {
		if advising, isAdvising := available.(Advising); isAdvising && !host.Enabled(available.Name()) {
			checks = append(checks, Check{Title: "suggestions for " + available.Name(), Run: advising.Advice})
		}
	}
	return checks
}

// runChecks runs every check, and the advice of the plugins that are off, at once and returns their
// findings in the order they were registered, each identical finding once. A check that is still
// running at the time limit becomes a warning, and the findings of the checks that finished are kept.
func (host *Host) runChecks() []Finding {
	checks := append(slices.Clone(host.checks), host.adviceChecks()...)
	results := make([]chan []Finding, len(checks))
	for index, check := range checks {
		results[index] = make(chan []Finding, 1)
		go func() { results[index] <- check.Run() }()
	}
	expired := make(chan struct{})
	timer := time.AfterFunc(checkTimeLimit, func() { close(expired) })
	defer timer.Stop()

	var findings []Finding
	for index, check := range checks {
		checked, finished := awaitFindings(results[index], expired)
		if !finished {
			checked = []Finding{{
				Severity: Warning,
				Text:     fmt.Sprintf("The check %q did not finish within %s.", check.Title, checkTimeLimit),
				Fix:      "Run prs --setup again; if it keeps timing out, check the network and the tools the check uses.",
			}}
		}
		for _, finding := range checked {
			if !slices.Contains(findings, finding) {
				findings = append(findings, finding)
			}
		}
	}
	return findings
}

// awaitFindings waits for a check until the limit has expired, then takes a last look, so a check
// that finished is never reported as slow.
func awaitFindings(result <-chan []Finding, expired <-chan struct{}) ([]Finding, bool) {
	select {
	case findings := <-result:
		return findings, true
	case <-expired:
	}
	select {
	case findings := <-result:
		return findings, true
	default:
		return nil, false
	}
}

// referenceLine ends every report so that a person or an agent knows where every setting is shown.
const referenceLine = "Every setting, with comments: prs --reference"

// WriteSetup writes the report of prs --setup for the configuration file at the path and says
// whether it found a problem. It writes the starter when there is no file, which is the only
// change it makes. It never starts the board or serves the tools.
func WriteSetup(out io.Writer, path string, available []Plugin) (problems bool) {
	created, err := writeStarterIfMissing(path)
	if created {
		fmt.Fprintf(out, "Configuration: %s (written from the starter just now; edit it, then run prs --setup again)\n\n", path)
	} else {
		fmt.Fprintf(out, "Configuration: %s\n\n", path)
	}

	var host *Host
	if err == nil {
		var file *config.File
		if file, err = config.Load(path); err == nil {
			host, err = NewHost(path, file, available)
		}
	}
	if err != nil {
		writeFindings(out, []Finding{{Severity: Problem, Text: err.Error()}})
		problems = true
	} else {
		problems = host.writeReport(out)
	}
	fmt.Fprintln(out)
	fmt.Fprintln(out, referenceLine)
	return problems
}

func writeStarterIfMissing(path string) (created bool, err error) {
	if _, err := os.Stat(path); !errors.Is(err, fs.ErrNotExist) {
		return false, nil
	}
	if err := config.WriteStarter(path); err != nil {
		return false, err
	}
	return true, nil
}

// writeFindings writes the findings grouped from problems to passed, leaving out an empty
// group, and says whether any is a problem.
func writeFindings(out io.Writer, findings []Finding) (problems bool) {
	headings := []struct {
		severity Severity
		title    string
	}{{Problem, "Problems"}, {Warning, "Warnings"}, {Suggestion, "Suggestions"}, {Passed, "Passed"}}
	for _, heading := range headings {
		wrote := false
		for _, finding := range findings {
			if finding.Severity != heading.severity {
				continue
			}
			if !wrote {
				fmt.Fprintln(out, heading.title)
				wrote = true
			}
			fmt.Fprintln(out, "  "+finding.Text)
			if finding.Fix != "" {
				fmt.Fprintln(out, "    Fix: "+finding.Fix)
			}
		}
	}
	return slices.ContainsFunc(findings, func(finding Finding) bool { return finding.Severity == Problem })
}

// writeReport runs the checks and writes their findings, then the plugins that the
// configuration file leaves off. It says whether any finding is a problem.
func (host *Host) writeReport(out io.Writer) (problems bool) {
	problems = writeFindings(out, host.runChecks())

	var lines []string
	for _, available := range host.available {
		if host.Enabled(available.Name()) {
			continue
		}
		if described, ok := available.(Described); ok {
			lines = append(lines, "  "+available.Name()+": "+described.Description())
		} else {
			lines = append(lines, "  "+available.Name())
		}
	}
	if len(lines) > 0 {
		fmt.Fprintln(out)
		fmt.Fprintln(out, "Plugins that are off")
		fmt.Fprintln(out, strings.Join(lines, "\n"))
	}
	return problems
}
