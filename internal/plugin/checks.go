package plugin

import (
	"fmt"
	"io"
	"net"
	"os/exec"
	"slices"
	"strings"
	"time"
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

// Described is a plugin that can say what it adds and what it needs, for prs --setup's list of
// plugins that are off.
type Described interface {
	Description() string
}

// checkTimeLimit is how long a check may run before the report gives up on it. Tests shorten it.
var checkTimeLimit = 15 * time.Second

// lookPath and listen are what the host's own checks ask of the machine. Tests replace them.
var (
	lookPath = exec.LookPath
	listen   = net.Listen
)

// recommendedMCPAddress is the address the report suggests when none is set.
const recommendedMCPAddress = "127.0.0.1:7341"

// AddCheck registers something for prs --setup to test.
func (host *Host) AddCheck(check Check) {
	host.checks = append(host.checks, check)
}

// addOwnChecks registers the checks of the settings the host itself reads.
func (host *Host) addOwnChecks() {
	editor := host.file.Editor
	host.AddCheck(Check{Title: "[editor] command", Run: func() []Finding {
		return []Finding{executableFinding("[editor] command", editor.Command[0])}
	}})
	if len(editor.TextCommand) > 0 {
		host.AddCheck(Check{Title: "[editor] text_command", Run: func() []Finding {
			return []Finding{executableFinding("[editor] text_command", editor.TextCommand[0])}
		}})
	}
	address := host.file.MCP.Address
	host.AddCheck(Check{Title: "[mcp] address", Run: func() []Finding { return mcpAddressFindings(address) }})
}

// executableFinding says whether the executable that a setting names is on the PATH.
func executableFinding(setting, executable string) Finding {
	if _, err := lookPath(executable); err != nil {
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
			Fix: fmt.Sprintf("Set [mcp] address = %q, then run: claude mcp add --transport http prs http://%s/mcp",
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

// runChecks runs every check at once and returns their findings in the order the checks were
// registered. A check that is still running at the time limit becomes a warning.
func (host *Host) runChecks() []Finding {
	results := make([]chan []Finding, len(host.checks))
	for index, check := range host.checks {
		results[index] = make(chan []Finding, 1)
		go func() { results[index] <- check.Run() }()
	}
	timer := time.NewTimer(checkTimeLimit)
	defer timer.Stop()
	expired := false
	var findings []Finding
	for index, check := range host.checks {
		var checked []Finding
		finished := false
		if expired {
			select {
			case checked = <-results[index]:
				finished = true
			default:
			}
		} else {
			select {
			case checked = <-results[index]:
				finished = true
			case <-timer.C:
				expired = true
			}
		}
		if finished {
			findings = append(findings, checked...)
			continue
		}
		findings = append(findings, Finding{
			Severity: Warning,
			Text:     fmt.Sprintf("The check %q did not finish within %s.", check.Title, checkTimeLimit),
			Fix:      "Run prs --setup again; if it keeps timing out, check the network and the tools the check uses.",
		})
	}
	return findings
}

// WriteFindings writes the findings grouped from problems to passed, leaving out an empty
// group, and says whether any is a problem.
func WriteFindings(out io.Writer, findings []Finding) (problems bool) {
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

// WriteSetupReport runs the checks and writes their findings, then the plugins that the
// configuration file leaves off. It says whether any finding is a problem.
func (host *Host) WriteSetupReport(out io.Writer) (problems bool) {
	problems = WriteFindings(out, host.runChecks())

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
