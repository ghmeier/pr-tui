package configtest

import (
	"os"
	"path/filepath"
	"testing"

	"github.com/ghmeier/pr-tui/internal/config"
)

func ResolveIn(directory string) func(path string) (string, error) {
	return func(path string) (string, error) { return config.ResolveInDirectory(path, directory) }
}

func Load(t *testing.T, text string) *config.File {
	t.Helper()
	path := filepath.Join(t.TempDir(), "config.toml")
	if err := os.WriteFile(path, []byte(text), 0o600); err != nil {
		t.Fatal(err)
	}
	file, err := config.Load(path)
	if err != nil {
		t.Fatal(err)
	}
	return file
}
