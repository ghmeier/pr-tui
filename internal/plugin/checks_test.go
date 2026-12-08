package plugin

import (
	"bytes"
	"errors"
	"net"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/ghmeier/pr-tui/internal/config"
	"github.com/ghmeier/pr-tui/internal/shell"
)

// describedPlugin is a fake plugin that says what it adds.
type describedPlugin struct {
	fakePlugin
	description string
}

func (plugin describedPlugin) Description() string { return plugin.description }

func checkPlugin(name string, checks ...Check) fakePlugin {
	return fakePlugin{name: name, setup: func(host *Host) error {
		for _, check := range checks {
			host.AddCheck(check)
		}
		return nil
	}}
}

func finding(severity Severity, text, fix string) Check {
	return Check{Title: text, Run: func() []Finding { return []Finding{{Severity: severity, Text: text, Fix: fix}} }}
}

// setupReport builds a host from the configuration text and writes its report.
func setupReport(t *testing.T, text string, plugins ...Plugin) (string, bool) {
	t.Helper()
	host, err := buildHost(t, text, plugins...)
	if err != nil {
		t.Fatal(err)
	}
	var output bytes.Buffer
	problems := host.writeReport(&output)
	return output.String(), problems
}

// withMachine replaces what the host's own checks ask of the machine, for one test.
func withMachine(t *testing.T, found func(executable string) bool, listenError error) {
	t.Helper()
	previousLookPath, previousListen := shell.LookPath, listen
	t.Cleanup(func() { shell.LookPath, listen = previousLookPath, previousListen })
	shell.LookPath = func(executable string) (string, error) {
		if found(executable) {
			return "/bin/" + executable, nil
		}
		return "", &exec.Error{Name: executable, Err: exec.ErrNotFound}
	}
	listen = func(string, string) (net.Listener, error) {
		if listenError != nil {
			return nil, listenError
		}
		return fakeListener{}, nil
	}
}

type fakeListener struct{ net.Listener }

func (fakeListener) Close() error { return nil }

func TestSetupReportGroupsFindingsFromProblemsToPassed(t *testing.T) {
	withMachine(t, func(string) bool { return true }, nil)

	output, problems := setupReport(t, "plugins = [\"first\", \"second\"]\n",
		checkPlugin("first", finding(Passed, "all good", ""), finding(Warning, "a warning", "warning fix")),
		checkPlugin("second", finding(Suggestion, "a suggestion", "suggestion fix"), finding(Problem, "a problem", "problem fix")),
	)

	if !problems {
		t.Fatal("a problem was found, but the report says there is none")
	}
	wantInOrder := []string{
		"Problems\n  a problem\n    Fix: problem fix\n",
		"Warnings\n  a warning\n    Fix: warning fix\n",
		"Suggestions\n  a suggestion\n    Fix: suggestion fix\n",
		"Passed\n  all good\n",
	}
	assertInOrder(t, output, wantInOrder)
}

func TestSetupReportLeavesOutEmptyGroupsAndSaysThereIsNoProblem(t *testing.T) {
	withMachine(t, func(string) bool { return true }, nil)

	output, problems := setupReport(t, "plugins = [\"first\"]\n[mcp]\naddress = \"127.0.0.1:7777\"\n", checkPlugin("first", finding(Warning, "a warning", "fix it")))

	if problems {
		t.Fatalf("a warning is not a problem:\n%s", output)
	}
	if strings.Contains(output, "Problems") || strings.Contains(output, "Suggestions") {
		t.Fatalf("an empty group should be left out:\n%s", output)
	}
}

func TestSetupReportKeepsTheOrderTheChecksWereRegisteredWithinAGroup(t *testing.T) {
	withMachine(t, func(string) bool { return true }, nil)

	output, _ := setupReport(t, "plugins = [\"first\"]\n",
		checkPlugin("first", finding(Warning, "warning one", "fix"), finding(Warning, "warning two", "fix")))

	assertInOrder(t, output, []string{"warning one", "warning two"})
}

func TestSetupReportWarnsNamingACheckThatExceedsTheTimeLimit(t *testing.T) {
	withMachine(t, func(string) bool { return true }, nil)
	previous := checkTimeLimit
	checkTimeLimit = 20 * time.Millisecond
	t.Cleanup(func() { checkTimeLimit = previous })
	release := make(chan struct{})
	t.Cleanup(func() { close(release) })
	stuck := Check{Title: "stuck lookup", Run: func() []Finding {
		<-release
		return nil
	}}

	output, problems := setupReport(t, "plugins = [\"first\"]\n", checkPlugin("first", stuck, finding(Passed, "quick check", "")))

	if problems {
		t.Fatalf("a timeout is a warning:\n%s", output)
	}
	assertInOrder(t, output, []string{"Warnings\n  The check \"stuck lookup\" did not finish", "Passed\n  quick check"})
}

func TestSetupReportListsAPluginThatIsOffWithItsDescriptionOrItsNameAlone(t *testing.T) {
	withMachine(t, func(string) bool { return true }, nil)
	described := describedPlugin{fakePlugin: fakePlugin{name: "described"}, description: "boards of fruit."}
	bare := fakePlugin{name: "bare"}
	enabled := fakePlugin{name: "enabled"}

	output, _ := setupReport(t, "plugins = [\"enabled\"]\n", enabled, described, bare)

	assertInOrder(t, output, []string{"Plugins that are off\n  described: boards of fruit.\n  bare\n"})
	if strings.Contains(output, "  enabled") {
		t.Fatalf("a plugin that is on is not listed as off:\n%s", output)
	}
}

func TestSetupReportLeavesOutThePluginListWhenNoneIsOff(t *testing.T) {
	withMachine(t, func(string) bool { return true }, nil)

	output, _ := setupReport(t, "plugins = [\"enabled\"]\n", fakePlugin{name: "enabled"})

	if strings.Contains(output, "Plugins that are off") {
		t.Fatalf("output:\n%s", output)
	}
}

// advisingPlugin is a fake plugin that suggests turning itself on and counts how often it is asked.
type advisingPlugin struct {
	fakePlugin
	advice []Finding
	asked  *int
}

func (plugin advisingPlugin) Advice() []Finding {
	*plugin.asked++
	return plugin.advice
}

func TestSetupReportShowsTheAdviceOfAPluginThatIsOff(t *testing.T) {
	withMachine(t, func(string) bool { return true }, nil)
	advice := Finding{Severity: Suggestion, Text: "fruit is ripe", Fix: "add fruit to plugins"}
	asked := 0

	output, problems := setupReport(t, "plugins = []\n", advisingPlugin{fakePlugin: fakePlugin{name: "fruit"}, advice: []Finding{advice}, asked: &asked})

	if problems {
		t.Fatalf("a suggestion is not a problem:\n%s", output)
	}
	assertInOrder(t, output, []string{"Suggestions\n", "  " + advice.Text + "\n    Fix: " + advice.Fix + "\n"})
}

func TestSetupReportDoesNotAskAnEnabledPluginForAdvice(t *testing.T) {
	withMachine(t, func(string) bool { return true }, nil)
	asked := 0

	output, _ := setupReport(t, "plugins = [\"fruit\"]\n", advisingPlugin{
		fakePlugin: fakePlugin{name: "fruit"}, advice: []Finding{{Severity: Suggestion, Text: "fruit is ripe"}}, asked: &asked,
	})

	if asked != 0 || strings.Contains(output, "fruit is ripe") {
		t.Fatalf("asked %d times, output:\n%s", asked, output)
	}
}

func TestSetupReportShowsAFindingThatSeveralChecksShareOnce(t *testing.T) {
	withMachine(t, func(string) bool { return true }, nil)
	shared := finding(Warning, "pears are missing", "buy pears")

	output, _ := setupReport(t, "plugins = [\"first\", \"second\"]\n", checkPlugin("first", shared), checkPlugin("second", shared))

	if count := strings.Count(output, "pears are missing"); count != 1 {
		t.Fatalf("the finding appears %d times, expected once:\n%s", count, output)
	}
}

func TestEditorCommandIsAWarningWhenItsExecutableIsNotOnThePath(t *testing.T) {
	withMachine(t, func(string) bool { return false }, nil)

	output, problems := setupReport(t, "plugins = []\n[editor]\ncommand = [\"nosuch-editor\", \"--wait\"]\n")

	if problems {
		t.Fatalf("a missing editor is a warning:\n%s", output)
	}
	assertInOrder(t, output, []string{"Warnings\n  [editor] command runs \"nosuch-editor\", which is not on the PATH.\n    Fix: "})
}

func TestEditorCommandPassesWhenItsExecutableIsOnThePath(t *testing.T) {
	withMachine(t, func(string) bool { return true }, nil)

	output, _ := setupReport(t, "plugins = []\n[editor]\ncommand = [\"my-editor\"]\ntext_command = [\"my-text-editor\"]\n")

	assertInOrder(t, output, []string{"Passed\n  [editor] command runs \"my-editor\"", "[editor] text_command runs \"my-text-editor\""})
	if strings.Contains(output, "Warnings") {
		t.Fatalf("output:\n%s", output)
	}
}

func TestTextCommandIsOnlyCheckedWhenItIsSet(t *testing.T) {
	withMachine(t, func(string) bool { return true }, nil)

	output, _ := setupReport(t, "plugins = []\n")

	if strings.Contains(output, "text_command") {
		t.Fatalf("output:\n%s", output)
	}
}

func TestEmptyMCPAddressIsASuggestionToSetItAndAddItToClaudeCode(t *testing.T) {
	withMachine(t, func(string) bool { return true }, nil)

	output, problems := setupReport(t, "plugins = []\n")

	if problems {
		t.Fatalf("a suggestion is not a problem:\n%s", output)
	}
	assertInOrder(t, output, []string{"Suggestions\n  [mcp] address is not set", "claude mcp add --transport http --scope user prs http://127.0.0.1:7341/mcp"})
}

func TestMCPAddressInUseIsAWarningThatSaysARunningPrsMayHoldIt(t *testing.T) {
	withMachine(t, func(string) bool { return true }, errors.New("address already in use"))

	output, problems := setupReport(t, "plugins = []\n[mcp]\naddress = \"127.0.0.1:7777\"\n")

	if problems {
		t.Fatalf("a busy port is a warning:\n%s", output)
	}
	assertInOrder(t, output, []string{"Warnings\n  [mcp] address \"127.0.0.1:7777\" cannot be listened on: address already in use. A running prs may hold it."})
}

func TestMCPAddressThatIsFreePasses(t *testing.T) {
	withMachine(t, func(string) bool { return true }, nil)

	output, _ := setupReport(t, "plugins = []\n[mcp]\naddress = \"127.0.0.1:7777\"\n")

	assertInOrder(t, output, []string{"Passed\n", "[mcp] address \"127.0.0.1:7777\" is free"})
	if strings.Contains(output, "Warnings") || strings.Contains(output, "Suggestions") {
		t.Fatalf("output:\n%s", output)
	}
}

func TestSetupWritesTheStarterWhenThereIsNoFileAndSaysSo(t *testing.T) {
	path := filepath.Join(t.TempDir(), "prs", "config.toml")
	var output bytes.Buffer

	WriteSetup(&output, path, nil)

	written, err := os.ReadFile(path)
	if err != nil || string(written) != config.Starter() {
		t.Fatalf("the starter was not written: %v", err)
	}
	assertInOrder(t, output.String(), []string{"Configuration: " + path + " (written from the starter just now"})
}

func TestSetupLeavesAnExistingFileAsItIs(t *testing.T) {
	withMachine(t, func(string) bool { return true }, nil)
	path := filepath.Join(t.TempDir(), "config.toml")
	text := "# my notes\nplugins = []\n"
	if err := os.WriteFile(path, []byte(text), 0o600); err != nil {
		t.Fatal(err)
	}
	var output bytes.Buffer

	WriteSetup(&output, path, nil)

	written, _ := os.ReadFile(path)
	if string(written) != text {
		t.Fatalf("the file changed:\n%s", written)
	}
	if strings.Contains(output.String(), "written from the starter") {
		t.Fatalf("report:\n%s", output.String())
	}
}

func TestSetupReportsAConfigurationThatDoesNotLoadAsAProblemAndSkipsTheChecks(t *testing.T) {
	path := filepath.Join(t.TempDir(), "config.toml")
	if err := os.WriteFile(path, []byte("refresh_interval = \"soon\"\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	var output bytes.Buffer

	problems := WriteSetup(&output, path, nil)

	if !problems {
		t.Fatalf("report:\n%s", output.String())
	}
	assertInOrder(t, output.String(), []string{"Problems\n  " + path, "refresh_interval", referenceLine})
	if strings.Contains(output.String(), "Passed") {
		t.Fatalf("checks should be skipped:\n%s", output.String())
	}
}

// assertInOrder checks that every part appears in the output, each after the one before it.
func assertInOrder(t *testing.T, output string, parts []string) {
	t.Helper()
	rest := output
	for _, part := range parts {
		index := strings.Index(rest, part)
		if index < 0 {
			t.Fatalf("expected %q, in this order, in:\n%s", part, output)
		}
		rest = rest[index+len(part):]
	}
}
