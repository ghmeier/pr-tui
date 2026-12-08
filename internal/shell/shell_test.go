package shell

import (
	"context"
	"errors"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

func TestRunKeepsTheKindOfFailureWhenTheProgramIsNotInstalled(t *testing.T) {
	_, err := Run("prs-test-program-that-does-not-exist")

	if !errors.Is(err, exec.ErrNotFound) {
		t.Fatalf("error = %v, expected it to wrap exec.ErrNotFound", err)
	}
}

func TestRunReportsWhatTheCommandPrintedToStandardErrorWhenItFails(t *testing.T) {
	_, err := Run("sh", "-c", "echo went wrong >&2; exit 1")

	if err == nil || err.Error() != "went wrong" {
		t.Fatalf("error = %v", err)
	}
	if errors.Is(err, exec.ErrNotFound) {
		t.Fatalf("a failing command was reported as not installed")
	}
}

func TestRunInStartsTheCommandInTheGivenDirectory(t *testing.T) {
	directory := t.TempDir()

	output, err := RunIn(directory, "pwd")

	printed, resolveErr := filepath.EvalSymlinks(strings.TrimSpace(string(output)))
	expected, _ := filepath.EvalSymlinks(directory)
	if err != nil || resolveErr != nil || printed != expected {
		t.Fatalf("pwd printed %q, expected %q, error = %v", output, expected, err)
	}
}

func TestRunInReportsFailuresLikeRun(t *testing.T) {
	_, notInstalled := RunIn(t.TempDir(), "prs-test-program-that-does-not-exist")
	_, failing := RunIn(t.TempDir(), "sh", "-c", "echo went wrong >&2; exit 1")

	if !errors.Is(notInstalled, exec.ErrNotFound) {
		t.Fatalf("error = %v, expected it to wrap exec.ErrNotFound", notInstalled)
	}
	if failing == nil || failing.Error() != "went wrong" {
		t.Fatalf("error = %v", failing)
	}
}

func TestRunWithInputWritesTheTextToStandardInput(t *testing.T) {
	output, err := RunWithInput("typed text", "cat")

	if err != nil || string(output) != "typed text" {
		t.Fatalf("output = %q, error = %v", output, err)
	}
}

func TestRunInWithInputStartsTheCommandInTheDirectoryAndWritesTheTextToStandardInput(t *testing.T) {
	directory := t.TempDir()

	output, err := RunInWithInput(directory, "typed text", "sh", "-c", "pwd; cat")

	printed, typed, _ := strings.Cut(string(output), "\n")
	resolved, resolveErr := filepath.EvalSymlinks(printed)
	expected, _ := filepath.EvalSymlinks(directory)
	if err != nil || resolveErr != nil || resolved != expected || typed != "typed text" {
		t.Fatalf("output = %q, expected %q then the text, error = %v", output, expected, err)
	}
}

func TestRunWithInputReportsFailuresLikeRun(t *testing.T) {
	_, notInstalled := RunWithInput("text", "prs-test-program-that-does-not-exist")
	_, failing := RunWithInput("text", "sh", "-c", "echo went wrong >&2; exit 1")

	if !errors.Is(notInstalled, exec.ErrNotFound) {
		t.Fatalf("error = %v, expected it to wrap exec.ErrNotFound", notInstalled)
	}
	if failing == nil || failing.Error() != "went wrong" {
		t.Fatalf("error = %v", failing)
	}
}

func TestRunStopsACommandThatOutlivesTheTimeoutAndNamesTheProgramAndTheLimit(t *testing.T) {
	original := CommandTimeout
	CommandTimeout = 50 * time.Millisecond
	t.Cleanup(func() { CommandTimeout = original })

	started := time.Now()
	_, err := Run("sleep", "5")

	expected := "sleep did not finish within " + CommandTimeout.String()
	if err == nil || err.Error() != expected {
		t.Fatalf("error = %v, expected %q", err, expected)
	}
	if time.Since(started) > 3*time.Second {
		t.Fatalf("the command ran for %s after a timeout of %s", time.Since(started), CommandTimeout)
	}
}

func TestRunUntilExitSucceedsWhenAChildOfTheCommandKeepsTheOutputOpen(t *testing.T) {
	started := time.Now()
	output, err := RunUntilExit("sh", "-c", "sleep 5 & echo opened")

	if err != nil || strings.TrimSpace(string(output)) != "opened" {
		t.Fatalf("output = %q, error = %v", output, err)
	}
	if time.Since(started) > 3*time.Second {
		t.Fatalf("the call waited %s for the child", time.Since(started))
	}
}

func TestRunInWithInputContextStopsTheCommandWhenTheContextIsCancelled(t *testing.T) {
	ctx, cancel := context.WithCancel(context.Background())
	time.AfterFunc(50*time.Millisecond, cancel)

	started := time.Now()
	_, err := RunInWithInputContext(ctx, "", "", "sleep", "5")

	if !errors.Is(err, context.Canceled) {
		t.Fatalf("error = %v, expected it to wrap context.Canceled", err)
	}
	if time.Since(started) > 3*time.Second {
		t.Fatalf("the command kept running for %s after the context was cancelled", time.Since(started))
	}
}

func TestRunInWithInputContextAppliesNoTimeoutOfItsOwn(t *testing.T) {
	original := CommandTimeout
	CommandTimeout = time.Millisecond
	t.Cleanup(func() { CommandTimeout = original })

	output, err := RunInWithInputContext(context.Background(), "", "", "sh", "-c", "sleep 0.1; echo done")

	if err != nil || strings.TrimSpace(string(output)) != "done" {
		t.Fatalf("output = %q, error = %v", output, err)
	}
}

func TestOpenURLRunsTheOpenerOfTheOperatingSystem(t *testing.T) {
	const address = "https://example.com/pull/1"
	for operatingSystem, opener := range map[string]string{"darwin": "open", "linux": "xdg-open"} {
		t.Run(operatingSystem, func(t *testing.T) {
			var recorded []string
			originalRun, originalSystem := Run, OperatingSystem
			Run = func(arguments ...string) ([]byte, error) {
				recorded = arguments
				return nil, nil
			}
			OperatingSystem = operatingSystem
			t.Cleanup(func() { Run, OperatingSystem = originalRun, originalSystem })

			err := OpenURL(address)

			if err != nil || len(recorded) != 2 || recorded[0] != opener || recorded[1] != address {
				t.Fatalf("ran %v, error = %v, expected %s %s", recorded, err, opener, address)
			}
		})
	}
}
