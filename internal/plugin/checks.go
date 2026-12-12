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

type Check struct {
	Title string
	Run   func() []Finding
}

type Severity int

const (
	Passed Severity = iota
	Suggestion
	Warning
	Problem
)

type Finding struct {
	Severity Severity
	Text     string
	Fix      string
}

type Checker interface {
	Checks() []Check
}

type Advising interface {
	Advice() []Finding
}

type AdviceSources struct {
	sources []func() []Finding
}

func (advice *AdviceSources) Register(source func() []Finding) {
	advice.sources = append(advice.sources, source)
}

func (advice *AdviceSources) Advice() []Finding {
	var findings []Finding
	for _, source := range advice.sources {
		findings = append(findings, source()...)
	}
	return findings
}

func ProgramFinding(program string, missing Finding) Finding {
	if _, err := shell.LookPath(program); err != nil {
		return missing
	}
	return Finding{Severity: Passed, Text: program + " is on the PATH."}
}

type Described interface {
	Description() string
}

var checkTimeLimit = 15 * time.Second

var listen = net.Listen

const recommendedMCPAddress = "127.0.0.1:7341"

func (host *Host) AddCheck(check Check) {
	host.checks = append(host.checks, check)
}

func (host *Host) AddChecksOf(value any) {
	if checker, isChecker := value.(Checker); isChecker {
		for _, check := range checker.Checks() {
			host.AddCheck(check)
		}
	}
}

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

func (host *Host) adviceChecks() []Check {
	var checks []Check
	for _, available := range host.available {
		if advising, isAdvising := available.(Advising); isAdvising && !host.Enabled(available.Name()) {
			checks = append(checks, Check{Title: "suggestions for " + available.Name(), Run: advising.Advice})
		}
	}
	return checks
}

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

const referenceLine = "Every setting, with comments: prs --reference"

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
