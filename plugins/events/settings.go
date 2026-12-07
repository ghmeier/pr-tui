package events

import (
	"fmt"
	"os"
	"path/filepath"

	"github.com/ghmeier/pr-tui/internal/config"
)

const defaultKeepDays = 30

type settings struct {
	// databasePath is the absolute path of the SQLite file.
	databasePath string
	// keepDays is how many days of events are kept when prs starts; 0 keeps them all.
	keepDays int
}

// loadSettings reads the [events] table. The table is optional. A relative database path is found
// from the directory of the configuration file, and an empty one means the state directory.
func loadSettings(decodeSection func(name string, target any) error, configDirectory string) (settings, error) {
	var section struct {
		Database string `toml:"database"`
		KeepDays *int   `toml:"keep_days"`
	}
	if err := decodeSection(pluginName, &section); err != nil {
		return settings{}, err
	}
	loaded := settings{keepDays: defaultKeepDays}
	if section.KeepDays != nil {
		loaded.keepDays = *section.KeepDays
	}
	if loaded.keepDays < 0 {
		return settings{}, fmt.Errorf("[%s] keep_days must be 0 to keep events forever, or the number of days to keep them, not %d", pluginName, loaded.keepDays)
	}
	path, err := databasePath(section.Database, configDirectory)
	if err != nil {
		return settings{}, err
	}
	loaded.databasePath = path
	return loaded, nil
}

func databasePath(configured, configDirectory string) (string, error) {
	if configured == "" {
		stateDirectory := os.Getenv("XDG_STATE_HOME")
		if stateDirectory == "" {
			home, err := os.UserHomeDir()
			if err != nil {
				return "", fmt.Errorf("[%s] database is empty and the home directory is unknown, so set database: %w", pluginName, err)
			}
			stateDirectory = filepath.Join(home, ".local", "state")
		}
		return filepath.Join(stateDirectory, "prs", "events.db"), nil
	}
	expanded, err := config.ExpandHome(configured)
	if err != nil {
		return "", fmt.Errorf("[%s] database: %w", pluginName, err)
	}
	if !filepath.IsAbs(expanded) {
		expanded = filepath.Join(configDirectory, expanded)
	}
	return expanded, nil
}
