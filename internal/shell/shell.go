// Package shell runs external commands.
package shell

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"os/exec"
	"runtime"
	"strings"
	"time"
)

// CommandTimeout is how long Run, RunIn, RunWithInput, and RunInWithInput wait for a command, so
// that a program that hangs cannot block a board's refresh or a feed's polling forever. It suits
// the commands of a data source, such as gh, git, and apl, and the ones that hand a window or a
// link to the system. A command that is meant to run as long as the person or a model takes, such
// as an editor or a claude turn, uses RunUntilExit or RunInWithInputContext instead. Tests
// shorten it.
var CommandTimeout = 2 * time.Minute

// killedCommandGrace is how long to wait for a command's output to close after the command ends
// or is killed, because a child the command started can keep the pipes open.
const killedCommandGrace = time.Second

// OperatingSystem names the system the program runs on. Tests set it.
var OperatingSystem = runtime.GOOS

// commandError reports a failed command by what the command printed to standard error, and
// keeps the original error so callers can still ask what kind of failure it was, such as
// errors.Is(err, exec.ErrNotFound) for a program that is not installed.
type commandError struct {
	message string
	cause   error
}

func (err commandError) Error() string { return err.message }

func (err commandError) Unwrap() error { return err.cause }

// LookPath finds a program on the PATH. Tests replace it.
var LookPath = exec.LookPath

// Run runs an external command and returns its standard output. Tests replace it.
var Run = func(arguments ...string) ([]byte, error) {
	return runWithTimeout("", "", arguments)
}

// RunIn is Run with the command's working directory set, for a program that acts on the
// directory it is started in. Tests replace it.
var RunIn = func(directory string, arguments ...string) ([]byte, error) {
	return runWithTimeout(directory, "", arguments)
}

// RunWithInput is Run with the text written to the command's standard input, for a program that
// reads its prompt there. Tests replace it.
var RunWithInput = func(input string, arguments ...string) ([]byte, error) {
	return runWithTimeout("", input, arguments)
}

// RunInWithInput is RunIn with the text written to the command's standard input. Tests replace it.
var RunInWithInput = func(directory, input string, arguments ...string) ([]byte, error) {
	return runWithTimeout(directory, input, arguments)
}

// RunInWithInputContext is RunInWithInput that stops the command when the context ends, and
// applies no time limit of its own, so the caller chooses one. Tests replace it.
var RunInWithInputContext = func(ctx context.Context, directory, input string, arguments ...string) ([]byte, error) {
	return run(ctx, directory, input, arguments)
}

// RunUntilExit is Run with no time limit, for a command that waits for the person, such as an
// editor that runs until it is closed. Tests replace it.
var RunUntilExit = func(arguments ...string) ([]byte, error) {
	return run(context.Background(), "", "", arguments)
}

// OpenURL opens an address in the default browser. It goes through Run, which tests replace.
func OpenURL(url string) error {
	opener := "xdg-open"
	if OperatingSystem == "darwin" {
		opener = "open"
	}
	_, err := Run(opener, url)
	return err
}

func runWithTimeout(directory, input string, arguments []string) ([]byte, error) {
	limit := CommandTimeout
	ctx, cancel := context.WithTimeout(context.Background(), limit)
	defer cancel()
	output, err := run(ctx, directory, input, arguments)
	if errors.Is(err, context.DeadlineExceeded) {
		return nil, commandError{message: fmt.Sprintf("%s did not finish within %s", arguments[0], limit), cause: err}
	}
	return output, err
}

func run(ctx context.Context, directory, input string, arguments []string) ([]byte, error) {
	var standardError bytes.Buffer
	command := exec.CommandContext(ctx, arguments[0], arguments[1:]...)
	command.WaitDelay = killedCommandGrace
	command.Dir = directory
	if input != "" {
		command.Stdin = strings.NewReader(input)
	}
	command.Stderr = &standardError
	output, err := command.Output()
	// A command that succeeded but left a child holding its pipes open, such as a launcher that
	// started a browser, is not a failure; the wait delay only gave up on the pipes.
	if errors.Is(err, exec.ErrWaitDelay) && command.ProcessState != nil && command.ProcessState.Success() {
		return output, nil
	}
	if err != nil {
		if ctxErr := ctx.Err(); ctxErr != nil {
			return nil, commandError{message: arguments[0] + " stopped: " + ctxErr.Error(), cause: ctxErr}
		}
		message := strings.TrimSpace(standardError.String())
		if message == "" {
			message = err.Error()
		}
		return nil, commandError{message: message, cause: err}
	}
	return output, nil
}
