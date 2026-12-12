package events

import (
	"path/filepath"
	"strings"
	"testing"

	"github.com/ghmeier/pr-tui/internal/config/configtest"
)

func TestSettingsDefaultToTheStateDirectoryOrTheHomeDirectoryAndThirtyDays(t *testing.T) {
	state := t.TempDir()
	t.Setenv("XDG_STATE_HOME", state)

	loaded, err := loadSettings(configtest.Load(t, "").Section, configtest.ResolveIn(t.TempDir()))

	if err != nil || loaded.databasePath != filepath.Join(state, "prs", "events.db") || loaded.keepDays != 30 {
		t.Fatalf("settings = %+v, error = %v", loaded, err)
	}

	home := t.TempDir()
	t.Setenv("XDG_STATE_HOME", "")
	t.Setenv("HOME", home)

	fallback, err := loadSettings(configtest.Load(t, "").Section, configtest.ResolveIn(t.TempDir()))

	if expected := filepath.Join(home, ".local", "state", "prs", "events.db"); err != nil || fallback.databasePath != expected {
		t.Fatalf("path = %q, error = %v, expected %q", fallback.databasePath, err, expected)
	}
}

func TestSettingsFindARelativeDatabaseFromTheConfigurationDirectory(t *testing.T) {
	directory := t.TempDir()

	loaded, err := loadSettings(configtest.Load(t, "[events]\ndatabase = \"history/events.db\"\nkeep_days = 0\n").Section, configtest.ResolveIn(directory))

	if expected := filepath.Join(directory, "history", "events.db"); err != nil || loaded.databasePath != expected || loaded.keepDays != 0 {
		t.Fatalf("settings = %+v, error = %v, expected path %q", loaded, err, expected)
	}
}

func TestSettingsRejectNegativeKeepDaysNamingTheTableAndKey(t *testing.T) {
	_, err := loadSettings(configtest.Load(t, "[events]\nkeep_days = -1\n").Section, configtest.ResolveIn(t.TempDir()))

	if err == nil || !strings.Contains(err.Error(), "[events] keep_days") {
		t.Fatalf("error = %v", err)
	}
}
