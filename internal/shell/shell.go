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

var CommandTimeout = 2 * time.Minute

// A child the command started can keep the output pipes open after the command ends.
const killedCommandGrace = time.Second

var OperatingSystem = runtime.GOOS

type commandError struct {
	message string
	cause   error
}

func (err commandError) Error() string { return err.message }

func (err commandError) Unwrap() error { return err.cause }

var LookPath = exec.LookPath

var Run = func(arguments ...string) ([]byte, error) {
	return runWithTimeout("", "", arguments)
}

var RunIn = func(directory string, arguments ...string) ([]byte, error) {
	return runWithTimeout(directory, "", arguments)
}

var RunWithInput = func(input string, arguments ...string) ([]byte, error) {
	return runWithTimeout("", input, arguments)
}

var RunInWithInput = func(directory, input string, arguments ...string) ([]byte, error) {
	return runWithTimeout(directory, input, arguments)
}

var RunInWithInputContext = func(ctx context.Context, directory, input string, arguments ...string) ([]byte, error) {
	return run(ctx, directory, input, arguments)
}

var RunUntilExit = func(arguments ...string) ([]byte, error) {
	return run(context.Background(), "", "", arguments)
}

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
