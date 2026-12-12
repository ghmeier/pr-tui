package plugin

import (
	"errors"
	"os"
	"testing"
)

// TestMain keeps every test away from the real state directory. A test that needs one asks for a
// temporary one with useStateDirectory.
func TestMain(m *testing.M) {
	stateDirectory = func() (string, error) { return "", errors.New("no state directory in tests") }
	os.Exit(m.Run())
}
