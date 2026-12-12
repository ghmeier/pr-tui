package config

import (
	"fmt"
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"testing"
	"time"
)

const sectionsText = `
[pull_requests]
clone_root = "~/code"

[github]
repositories = ["acme/storefront"]
`

type exampleFile struct {
	plugin          string
	refreshInterval time.Duration
	editor          Editor
}

func newExampleFile() exampleFile {
	return exampleFile{
		plugin:          "calendar",
		refreshInterval: 7 * time.Minute,
		editor:          Editor{Name: "Test Editor", Command: []string{"test-editor", "--reuse-window"}},
	}
}

func fullConfigurationText(example exampleFile) string {
	var editorCommand []string
	for _, word := range example.editor.Command {
		editorCommand = append(editorCommand, fmt.Sprintf("%q", word))
	}
	return fmt.Sprintf(`
plugins = [%q]
refresh_interval = %q

[editor]
name = %q
command = [%s]
`, example.plugin, example.refreshInterval.String(), example.editor.Name, strings.Join(editorCommand, ", "))
}

func isolateEnvironment(t *testing.T) string {
	t.Helper()
	home := t.TempDir()
	t.Setenv("HOME", home)
	t.Setenv("PRS_CONFIG", "")
	t.Setenv("XDG_CONFIG_HOME", "")
	return home
}

func writeConfigurationFile(t *testing.T, text string) string {
	t.Helper()
	path := filepath.Join(t.TempDir(), "config.toml")
	if err := os.WriteFile(path, []byte(text), 0o600); err != nil {
		t.Fatal(err)
	}
	return path
}

func loadText(t *testing.T, text string) (*File, string, error) {
	t.Helper()
	path := writeConfigurationFile(t, text)
	file, err := Load(path)
	return file, path, err
}

func mustLoadText(t *testing.T, text string) *File {
	t.Helper()
	file, _, err := loadText(t, text)
	if err != nil {
		t.Fatal(err)
	}
	return file
}

func assertRejected(t *testing.T, text, key string) {
	t.Helper()
	_, path, err := loadText(t, text)
	if err == nil {
		t.Fatalf("expected an error naming %q", key)
	}
	if !strings.Contains(err.Error(), path) || !strings.Contains(err.Error(), key) {
		t.Fatalf("error %q should name the file %s and the key %q", err, path, key)
	}
}

func TestLoadReadsEveryKeyItOwns(t *testing.T) {
	example := newExampleFile()

	file := mustLoadText(t, fullConfigurationText(example))

	if !reflect.DeepEqual(file.Plugins, []string{example.plugin}) {
		t.Fatalf("plugins = %v, expected %v", file.Plugins, example.plugin)
	}
	if file.RefreshInterval != example.refreshInterval {
		t.Fatalf("refresh interval = %v, expected %v", file.RefreshInterval, example.refreshInterval)
	}
	if !reflect.DeepEqual(file.Editor, example.editor) {
		t.Fatalf("editor = %+v, expected %+v", file.Editor, example.editor)
	}
}

func TestLoadFillsDefaultsForAnEmptyFile(t *testing.T) {
	file := mustLoadText(t, "")

	if !reflect.DeepEqual(file.Plugins, defaultPlugins) || file.RefreshInterval != defaultRefreshInterval {
		t.Fatalf("plugins = %v, refresh interval = %v", file.Plugins, file.RefreshInterval)
	}
	expectedEditor := Editor{Name: defaultEditorName, Command: defaultEditorCommand}
	if !reflect.DeepEqual(file.Editor, expectedEditor) {
		t.Fatalf("editor = %+v, expected %+v", file.Editor, expectedEditor)
	}
	if file.MCP != (MCP{}) {
		t.Fatalf("mcp = %+v, expected the tools to be left unserved", file.MCP)
	}
}

func TestLoadRejectsADurationThatDoesNotParse(t *testing.T) {
	assertRejected(t, `refresh_interval = "soon"`, "refresh_interval")
}

func TestLoadRejectsADurationShorterThanOneSecond(t *testing.T) {
	for _, interval := range []string{"0s", "999ms"} {
		assertRejected(t, fmt.Sprintf("refresh_interval = %q", interval), "refresh_interval")
	}
}

func TestLoadAcceptsADurationOfExactlyOneSecond(t *testing.T) {
	file := mustLoadText(t, `refresh_interval = "1s"`)

	if file.RefreshInterval != time.Second {
		t.Fatalf("refresh interval = %v", file.RefreshInterval)
	}
}

func TestLoadReadsAStringEditorCommandAsOneExecutableEvenWithSpaces(t *testing.T) {
	executable := "/Applications/Some Editor.app/Contents/bin/edit"

	file := mustLoadText(t, fmt.Sprintf("[editor]\ncommand = %q\n", executable))

	if !reflect.DeepEqual(file.Editor.Command, []string{executable}) {
		t.Fatalf("editor command = %q", file.Editor.Command)
	}
}

func TestLoadRejectsEditorCommandsThatCannotRun(t *testing.T) {
	rejected := map[string]string{
		"an empty list":                    `[]`,
		"an empty string":                  `""`,
		"an empty first element":           `["", "--wait"]`,
		"a list with a non-string element": `["code", 3]`,
		"a number":                         `3`,
		"a table":                          `{ name = "code" }`,
	}

	for description, command := range rejected {
		t.Run(description, func(t *testing.T) {
			assertRejected(t, "[editor]\ncommand = "+command+"\n", "[editor] command")
		})
	}
}

func TestLoadReadsATextCommandAsAStringOrAList(t *testing.T) {
	asString := mustLoadText(t, "[editor]\ntext_command = \"/opt/My Tools/write\"\n")
	asList := mustLoadText(t, "[editor]\ntext_command = [\"kitty\", \"@\", \"launch\"]\n")

	if !reflect.DeepEqual(asString.Editor.TextCommand, []string{"/opt/My Tools/write"}) {
		t.Fatalf("string form = %q", asString.Editor.TextCommand)
	}
	if !reflect.DeepEqual(asList.Editor.TextCommand, []string{"kitty", "@", "launch"}) {
		t.Fatalf("list form = %q", asList.Editor.TextCommand)
	}
}

func TestLoadRejectsTextCommandsThatCannotRunAndNamesTheKey(t *testing.T) {
	rejected := map[string]struct{ value, message string }{
		"an empty list":                    {`[]`, "[editor] text_command needs an executable"},
		"a list with a non-string element": {`["kitty", 3]`, "[editor] text_command must contain only strings"},
		"a number":                         {`3`, "[editor] text_command must be a string or a list of strings"},
	}

	for description, example := range rejected {
		t.Run(description, func(t *testing.T) {
			assertRejected(t, "[editor]\ntext_command = "+example.value+"\n", example.message)
		})
	}
}

func TestLoadRejectsAnUnknownKeyAndNamesIt(t *testing.T) {
	rejected := map[string]struct{ text, key string }{
		"at the top level":    {`refresh_intervall = "3m"`, "refresh_intervall"},
		"in the editor table": {"[editor]\nnaem = \"code\"\n", "editor.naem"},
		"in the mcp table":    {"[mcp]\nport = 7341\n", "mcp.port"},
	}

	for description, example := range rejected {
		t.Run(description, func(t *testing.T) {
			assertRejected(t, example.text, example.key)
		})
	}
}

func TestLoadRejectsTextThatIsNotTOML(t *testing.T) {
	assertRejected(t, "this is not toml", "")
}

func TestLoadOfAMissingFileSaysToRunInit(t *testing.T) {
	path := filepath.Join(t.TempDir(), "absent.toml")

	_, err := Load(path)

	if err == nil || !strings.Contains(err.Error(), path) || !strings.Contains(err.Error(), "prs --setup") {
		t.Fatalf("error = %v, expected it to name %s and prs --setup", err, path)
	}
}

func TestSectionDecodesTheNamedTable(t *testing.T) {
	file := mustLoadText(t, sectionsText)
	var target struct {
		Repositories []string `toml:"repositories"`
	}

	err := file.Section("github", &target)

	if expected := []string{"acme/storefront"}; err != nil || !reflect.DeepEqual(target.Repositories, expected) {
		t.Fatalf("repositories = %v, err = %v, expected %v", target.Repositories, err, expected)
	}
}

func TestSectionRejectsAnUnknownKeyNamingTheSectionAndTheKey(t *testing.T) {
	rejected := map[string]struct{ text, key string }{
		"directly in the section": {"[github]\nreview_teem = \"engineering\"\n", "review_teem"},
		"in a nested table":       {"[github.nested]\nmistake = 1\n", "nested.mistake"},
	}

	for description, example := range rejected {
		t.Run(description, func(t *testing.T) {
			file := mustLoadText(t, example.text)
			var target struct {
				ReviewTeam string   `toml:"review_team"`
				Nested     struct{} `toml:"nested"`
			}

			err := file.Section("github", &target)

			if err == nil {
				t.Fatal("expected an error")
			}
			for _, expected := range []string{"[github]", example.key} {
				if !strings.Contains(err.Error(), expected) {
					t.Fatalf("error %q should contain %q", err, expected)
				}
			}
		})
	}
}

func TestSectionRejectsAValueOfTheWrongTypeNamingTheSection(t *testing.T) {
	file := mustLoadText(t, "[github]\nrepositories = \"not a list\"\n")
	var target struct {
		Repositories []string `toml:"repositories"`
	}

	err := file.Section("github", &target)

	if err == nil || !strings.Contains(err.Error(), "[github]") {
		t.Fatalf("error = %v, expected it to name [github]", err)
	}
}

func TestRejectUnknownSectionsNamesTheSectionNobodyReads(t *testing.T) {
	file := mustLoadText(t, "[editor]\nname = \"x\"\n[gitlab]\n"+sectionsText)

	err := file.RejectUnknownSections("pull_requests", "github")

	if err == nil || !strings.Contains(err.Error(), "[gitlab]") {
		t.Fatalf("error = %v, expected it to name [gitlab]", err)
	}
}

func TestSectionDecodesAMissingTableAsEmpty(t *testing.T) {
	file := mustLoadText(t, "")
	var target struct {
		Repositories []string `toml:"repositories"`
	}

	err := file.Section("github", &target)

	if err != nil || target.Repositories != nil {
		t.Fatalf("repositories = %v, err = %v", target.Repositories, err)
	}
}

func TestWriteStarterCreatesTheDirectoryAndAFileThatLoads(t *testing.T) {
	path := filepath.Join(t.TempDir(), "nested", "prs", "config.toml")

	err := WriteStarter(path)

	if err != nil {
		t.Fatal(err)
	}
	if _, err := Load(path); err != nil {
		t.Fatalf("the starter configuration should load unchanged: %v", err)
	}
}

func TestWriteStarterRefusesToOverwriteAnExistingFile(t *testing.T) {
	existing := "refresh_interval = \"1m\"\n"
	path := writeConfigurationFile(t, existing)

	err := WriteStarter(path)

	contents, _ := os.ReadFile(path)
	if err == nil || !strings.Contains(err.Error(), path) {
		t.Fatalf("error = %v, expected a refusal naming %s", err, path)
	}
	if string(contents) != existing {
		t.Fatalf("the existing file was changed to %q", contents)
	}
}

func TestResolvePathPrefersTheFlagOverTheEnvironment(t *testing.T) {
	isolateEnvironment(t)
	t.Setenv("PRS_CONFIG", "/from/environment.toml")
	t.Setenv("XDG_CONFIG_HOME", "/from/xdg")

	path, err := ResolvePath("/from/flag.toml")

	if err != nil || path != "/from/flag.toml" {
		t.Fatalf("path = %q, err = %v", path, err)
	}
}

func TestResolvePathFallsThroughPRSConfigThenXDGConfigHomeThenHome(t *testing.T) {
	cases := map[string]struct {
		environment, xdgConfigHome string
		expected                   func(home string) string
	}{
		"PRS_CONFIG wins over the configuration directories": {
			"/from/environment.toml", "/from/xdg",
			func(string) string { return "/from/environment.toml" },
		},
		"XDG_CONFIG_HOME is used when PRS_CONFIG is unset": {
			"", "/from/xdg",
			func(string) string { return filepath.Join("/from/xdg", "prs", "config.toml") },
		},
		"the configuration directory in home is the last resort": {
			"", "",
			func(home string) string { return filepath.Join(home, ".config", "prs", "config.toml") },
		},
	}

	for description, example := range cases {
		t.Run(description, func(t *testing.T) {
			home := isolateEnvironment(t)
			t.Setenv("PRS_CONFIG", example.environment)
			t.Setenv("XDG_CONFIG_HOME", example.xdgConfigHome)

			path, err := ResolvePath("")

			if expected := example.expected(home); err != nil || path != expected {
				t.Fatalf("path = %q, err = %v, expected %q", path, err, expected)
			}
		})
	}
}

func TestResolveInDirectoryMakesARelativePathRelativeToTheDirectory(t *testing.T) {
	isolateEnvironment(t)
	directory := t.TempDir()

	resolved, err := ResolveInDirectory("clones/main", directory)

	if expected := filepath.Join(directory, "clones", "main"); err != nil || resolved != expected {
		t.Fatalf("path = %q, err = %v, expected %q", resolved, err, expected)
	}
}

func TestExpandHomeReplacesALeadingTildeOnly(t *testing.T) {
	home := isolateEnvironment(t)
	absolute := t.TempDir()
	cases := map[string]struct{ path, expected string }{
		"a leading tilde":      {"~/code", filepath.Join(home, "code")},
		"an absolute path":     {absolute, absolute},
		"another user's tilde": {"~other/code", "~other/code"},
	}

	for description, example := range cases {
		t.Run(description, func(t *testing.T) {
			expanded, err := ExpandHome(example.path)

			if err != nil || expanded != example.expected {
				t.Fatalf("path = %q, err = %v, expected %q", expanded, err, example.expected)
			}
		})
	}
}

func TestLoadReadsLoopbackAddressesForTheTools(t *testing.T) {
	for _, address := range []string{"127.0.0.1:7341", "localhost:7341", "[::1]:7341"} {
		file := mustLoadText(t, fmt.Sprintf("[mcp]\naddress = %q\n", address))

		if file.MCP.Address != address {
			t.Fatalf("address = %q, expected %q", file.MCP.Address, address)
		}
	}
}

func TestLoadRejectsAnMCPAddressThatIsNotLoopbackOrHasNoPortAndNamesTheKey(t *testing.T) {
	for _, address := range []string{"0.0.0.0:7341", "192.168.1.5:7341", "example.com:7341", "127.0.0.1", "127.0.0.1:", "127.0.0.1:http", "127.0.0.1:70000", ":7341"} {
		assertRejected(t, fmt.Sprintf("[mcp]\naddress = %q\n", address), "[mcp] address")
	}
}
