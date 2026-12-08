package main

import (
	"bytes"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/ghmeier/pr-tui/internal/config"
)

func TestSetupWritesTheStarterWhenThereIsNoFileAndSaysSo(t *testing.T) {
	path := filepath.Join(t.TempDir(), "prs", "config.toml")
	var output bytes.Buffer

	runSetup(path, &output)

	written, err := os.ReadFile(path)
	if err != nil || string(written) != config.Starter() {
		t.Fatalf("the starter was not written: %v", err)
	}
	want := "Configuration: " + path + " (written from the starter just now; edit it, then run prs --setup again)"
	if !strings.Contains(output.String(), want) {
		t.Fatalf("report:\n%s", output.String())
	}
}

func TestSetupLeavesAnExistingFileAsItIs(t *testing.T) {
	path := filepath.Join(t.TempDir(), "config.toml")
	text := "# my notes\nplugins = [\"pull_requests\"]\n[github]\nrepositories = [\"a/b\"]\n"
	if err := os.WriteFile(path, []byte(text), 0o600); err != nil {
		t.Fatal(err)
	}
	var output bytes.Buffer

	runSetup(path, &output)

	written, _ := os.ReadFile(path)
	if string(written) != text {
		t.Fatalf("the file changed:\n%s", written)
	}
	if !strings.Contains(output.String(), "Configuration: "+path+"\n") || strings.Contains(output.String(), "written from the starter") {
		t.Fatalf("report:\n%s", output.String())
	}
}

func TestSetupReportsAConfigurationThatDoesNotLoadAsAProblem(t *testing.T) {
	path := filepath.Join(t.TempDir(), "config.toml")
	if err := os.WriteFile(path, []byte("refresh_interval = \"soon\"\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	var output bytes.Buffer

	problems := runSetup(path, &output)

	if !problems {
		t.Fatalf("report:\n%s", output.String())
	}
	for _, want := range []string{"Problems\n  " + path, "refresh_interval", referenceLine} {
		if !strings.Contains(output.String(), want) {
			t.Fatalf("report lacks %q:\n%s", want, output.String())
		}
	}
	if strings.Contains(output.String(), "Passed") {
		t.Fatalf("checks should be skipped:\n%s", output.String())
	}
}
