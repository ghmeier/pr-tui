package main

import (
	"os"
	"path/filepath"
	"regexp"
	"strconv"
	"strings"
	"testing"

	"github.com/ghmeier/pr-tui/internal/config"
	"github.com/ghmeier/pr-tui/internal/plugin"
)

// buildHostFromText writes the text as a configuration file and builds the host from it,
// returning the file's path so that error tests can check the message names it.
func buildHostFromText(t *testing.T, text string) (string, error) {
	t.Helper()
	path := filepath.Join(t.TempDir(), "config.toml")
	if err := os.WriteFile(path, []byte(text), 0o600); err != nil {
		t.Fatal(err)
	}
	_, err := buildHost(path)
	return path, err
}

// assertRejectedNamingTheFileOnce checks that the message names the file exactly once, and
// every one of the given parts.
func assertRejectedNamingTheFileOnce(t *testing.T, text string, parts ...string) {
	t.Helper()
	path, err := buildHostFromText(t, text)
	if err == nil {
		t.Fatalf("expected an error containing %q", parts)
	}
	if strings.Count(err.Error(), path) != 1 {
		t.Fatalf("error %q should name the file %s exactly once", err, path)
	}
	for _, part := range parts {
		if !strings.Contains(err.Error(), part) {
			t.Fatalf("error %q should contain %q", err, part)
		}
	}
}

// validGithubTable is a [github] table that its provider accepts.
const validGithubTable = "[github]\nrepositories = [\"a/b\"]\n"

func TestBuildHostAcceptsTheStarterConfiguration(t *testing.T) {
	path := filepath.Join(t.TempDir(), "config.toml")
	if err := config.WriteStarter(path); err != nil {
		t.Fatal(err)
	}

	_, err := buildHost(path)

	if err != nil {
		t.Fatal(err)
	}
}

// uncommentExamples turns the commented example tables and keys of the starter into settings, so
// that a test can load them. A commented line counts when, once its leading "# " is removed, it is
// a table header or a key assignment, and the key is not already set in that table. A value that
// starts an array and continues on the following lines is uncommented through its closing bracket.
func uncommentExamples(starter string) string {
	tableHeader := regexp.MustCompile(`^\[\[?[a-z_.]+\]\]?\s*$`)
	keyAssignment := regexp.MustCompile(`^([a-z_]+) = `)
	setKeys := map[string]bool{}
	openBrackets := 0
	var lines []string
	for _, line := range strings.Split(starter, "\n") {
		text, wasComment := strings.CutPrefix(line, "# ")
		if openBrackets > 0 {
			line = text
			openBrackets += strings.Count(line, "[") - strings.Count(line, "]")
			lines = append(lines, line)
			continue
		}
		if !wasComment {
			text = line
		}
		if tableHeader.MatchString(text) {
			setKeys = map[string]bool{}
			lines = append(lines, text)
			continue
		}
		if match := keyAssignment.FindStringSubmatch(text); match != nil && !setKeys[match[1]] {
			setKeys[match[1]] = true
			openBrackets = strings.Count(text, "[") - strings.Count(text, "]")
			lines = append(lines, text)
			continue
		}
		lines = append(lines, line)
	}
	return strings.Join(lines, "\n")
}

// replaceInStarter replaces the first occurrence of the example, and fails the test when the starter
// no longer has it, so that a change to the starter does not leave an example unchecked.
func replaceInStarter(t *testing.T, text, example, replacement string) string {
	t.Helper()
	if !strings.Contains(text, example) {
		t.Fatalf("the starter no longer contains %q", example)
	}
	return strings.Replace(text, example, replacement, 1)
}

func TestBuildHostAcceptsEveryExampleInTheStarterConfiguration(t *testing.T) {
	directory := t.TempDir()
	checkout := filepath.Join(directory, "checkout")
	if err := os.MkdirAll(filepath.Join(checkout, ".apl"), 0o755); err != nil {
		t.Fatal(err)
	}
	var names []string
	for _, registered := range plugin.Registered() {
		names = append(names, strconv.Quote(registered.Name()))
	}
	text := uncommentExamples(config.Starter())
	text = replaceInStarter(t, text, "plugins = [\"pull_requests\"]\n", "plugins = ["+strings.Join(names, ", ")+"]\n")
	text = replaceInStarter(t, text, `repositories = ["~/git/your-repository"]`, "repositories = ["+strconv.Quote(checkout)+"]")
	text = replaceInStarter(t, text, `database = ""`, "database = "+strconv.Quote(filepath.Join(directory, "events.db")))
	for _, example := range []string{"[agent_plans]", "[agent_sessions]", "[watcher]", "[events]", "[workflows]", "[tickets]", "[mcp]", "[[workflows.sections]]"} {
		if !strings.Contains(text, "\n"+example+"\n") {
			t.Fatalf("the starter has no %s table to try; the examples were not uncommented", example)
		}
	}
	path := filepath.Join(directory, "config.toml")
	if err := os.WriteFile(path, []byte(text), 0o600); err != nil {
		t.Fatal(err)
	}

	_, err := buildHost(path)

	if err != nil {
		t.Fatalf("%v\n%s", err, text)
	}
}

func TestBuildHostRejectsASectionNoPluginReads(t *testing.T) {
	assertRejectedNamingTheFileOnce(t, validGithubTable+"[gitlab]\nrepositories = [\"a/b\"]\n", "[gitlab]")
}

func TestBuildHostRejectsAnUnknownKeyInASectionNamingTheSectionAndTheKey(t *testing.T) {
	assertRejectedNamingTheFileOnce(t, "[github]\nrepositories = [\"a/b\"]\nreview_teem = \"x\"\n", "[github]", "review_teem")
	assertRejectedNamingTheFileOnce(t, "[pull_requests]\nclone_rot = \"~/code\"\n"+validGithubTable, "[pull_requests]", "clone_rot")
}

func TestBuildHostRejectsAPluginThatIsNotRegisteredAndListsTheRegisteredOnes(t *testing.T) {
	assertRejectedNamingTheFileOnce(t, `plugins = ["calendar"]`, `"calendar"`, "pull_requests")
}

func TestBuildHostRejectsAProviderThatIsNotRegistered(t *testing.T) {
	assertRejectedNamingTheFileOnce(t, "[pull_requests]\nprovider = \"gitlab\"\n", `"gitlab"`)
}

func TestBuildHostRejectsTheOldShapeWhereRepositoriesLiveInPullRequests(t *testing.T) {
	assertRejectedNamingTheFileOnce(t, "[pull_requests]\nrepositories = [\"a/b\"]\n", "repositories", "[github]")
	assertRejectedNamingTheFileOnce(t, "[pull_requests]\nreview_team = \"x\"\n", "review_team", "[github]")
}
