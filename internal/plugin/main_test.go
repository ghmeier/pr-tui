package plugin

import (
	"errors"
	"os"
	"testing"
)

func TestMain(m *testing.M) {
	stateDirectory = func() (string, error) { return "", errors.New("no state directory in tests") }
	stateWriteDelay = 0
	os.Exit(m.Run())
}
