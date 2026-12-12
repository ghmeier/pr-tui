package watcher

import (
	"os"
	"path/filepath"
	"reflect"
	"strconv"
	"strings"
	"testing"

	"github.com/ghmeier/pr-tui/internal/config/configtest"
)

func TestSettingsDefaultWhenTheTableIsMissing(t *testing.T) {
	loaded, err := loadSettings(configtest.Load(t, "").Section, configtest.ResolveIn(t.TempDir()))

	expected := settings{providerName: "claude", model: "sonnet", maxTurnsPerHour: 30, tiers: []string{"my_drafts", "my_awaiting_review", "my_reviewed"}, ignoredEvents: defaultIgnoredEvents}
	if err != nil || !reflect.DeepEqual(loaded, expected) {
		t.Fatalf("settings = %+v, error = %v", loaded, err)
	}
}

func TestSettingsReadEveryKey(t *testing.T) {
	text := "[watcher]\nprovider = \"other\"\nmodel = \"opus\"\nmax_turns_per_hour = 5\ninstructions = \"Be brief.\"\n"

	loaded, err := loadSettings(configtest.Load(t, text).Section, configtest.ResolveIn(t.TempDir()))

	expected := settings{providerName: "other", model: "opus", maxTurnsPerHour: 5, instructions: "Be brief.", tiers: defaultTiers, ignoredEvents: defaultIgnoredEvents}
	if err != nil || !reflect.DeepEqual(loaded, expected) {
		t.Fatalf("settings = %+v, error = %v", loaded, err)
	}
}

func TestSettingsRejectAnEmptyModelNamingTheTableAndKey(t *testing.T) {
	_, err := loadSettings(configtest.Load(t, "[watcher]\nmodel = \"\"\n").Section, configtest.ResolveIn(t.TempDir()))

	if err == nil || !strings.Contains(err.Error(), "[watcher] model") {
		t.Fatalf("error = %v", err)
	}
}

func TestSettingsRejectFewerThanOneTurnPerHourNamingTheTableAndKey(t *testing.T) {
	for _, value := range []string{"0", "-3"} {
		_, err := loadSettings(configtest.Load(t, "[watcher]\nmax_turns_per_hour = "+value+"\n").Section, configtest.ResolveIn(t.TempDir()))

		if err == nil || !strings.Contains(err.Error(), "[watcher] max_turns_per_hour") {
			t.Fatalf("value %s: error = %v", value, err)
		}
	}
}

func TestSettingsReadIgnoredEventsWithABoardAKindOrBothAndReplaceTheDefault(t *testing.T) {
	text := "[watcher]\nignored_events = [\n  { board = \"workflows:CI\" },\n  { kind = \"run_started\" },\n  { board = \"workflows:Deploys\", kind = \"run_failed\" },\n]\n"

	loaded, err := loadSettings(configtest.Load(t, text).Section, configtest.ResolveIn(t.TempDir()))

	expected := []ignoredEvent{{board: "workflows:CI"}, {kind: "run_started"}, {board: "workflows:Deploys", kind: "run_failed"}}
	if err != nil || !reflect.DeepEqual(loaded.ignoredEvents, expected) {
		t.Fatalf("ignored events = %+v, error = %v", loaded.ignoredEvents, err)
	}
}

func TestSettingsIgnoreNothingForAnEmptyIgnoredEventsList(t *testing.T) {
	loaded, err := loadSettings(configtest.Load(t, "[watcher]\nignored_events = []\n").Section, configtest.ResolveIn(t.TempDir()))

	if err != nil || len(loaded.ignoredEvents) != 0 {
		t.Fatalf("ignored events = %+v, error = %v", loaded.ignoredEvents, err)
	}
}

func TestSettingsRejectAnIgnoredEventsEntryWithNeitherBoardNorKindNamingTheEntry(t *testing.T) {
	text := "[watcher]\nignored_events = [{ kind = \"opened\" }, {}]\n"

	_, err := loadSettings(configtest.Load(t, text).Section, configtest.ResolveIn(t.TempDir()))

	if err == nil || !strings.Contains(err.Error(), "[watcher] ignored_events entry 2") {
		t.Fatalf("error = %v", err)
	}
}

func TestNewProviderBuildsTheRegisteredProviderWithTheSettings(t *testing.T) {
	expected := newFakeProvider()
	registerFake(t, expected)

	provider, err := newProvider("fake", ProviderSettings{Model: "opus"})

	if err != nil || provider != Provider(expected) || expected.settings.Model != "opus" {
		t.Fatalf("provider = %v, error = %v, settings = %+v", provider, err, expected.settings)
	}
}

func TestSettingsReadTiersAndEffort(t *testing.T) {
	loaded, err := loadSettings(configtest.Load(t, "[watcher]\ntiers = [\"my_drafts\", \"others\"]\neffort = \"xhigh\"\n").Section, configtest.ResolveIn(t.TempDir()))

	if err != nil || !reflect.DeepEqual(loaded.tiers, []string{"my_drafts", "others"}) || loaded.effort != "xhigh" {
		t.Fatalf("settings = %+v, error = %v", loaded, err)
	}
}

func TestSettingsRejectAnUnknownOrRepeatedTierNamingTheKeyAndListingTheValidOnes(t *testing.T) {
	for _, list := range []string{"[\"nonsense\"]", "[\"others\", \"others\"]"} {
		_, err := loadSettings(configtest.Load(t, "[watcher]\ntiers = "+list+"\n").Section, configtest.ResolveIn(t.TempDir()))

		if err == nil || !strings.Contains(err.Error(), "[watcher] tiers") || !strings.Contains(err.Error(), "my_drafts") {
			t.Fatalf("list %s: error = %v", list, err)
		}
	}
}

func TestSettingsRejectAnEffortThatIsNotOneOfTheLevelsNamingTheKey(t *testing.T) {
	_, err := loadSettings(configtest.Load(t, "[watcher]\neffort = \"extreme\"\n").Section, configtest.ResolveIn(t.TempDir()))

	if err == nil || !strings.Contains(err.Error(), "[watcher] effort") || !strings.Contains(err.Error(), "xhigh") {
		t.Fatalf("error = %v", err)
	}
}

func TestSettingsResolveTheInstructionsFileAgainstTheConfigurationDirectoryOrTheHomeDirectory(t *testing.T) {
	directory := t.TempDir()
	if err := os.WriteFile(filepath.Join(directory, "more.md"), []byte("More."), 0o600); err != nil {
		t.Fatal(err)
	}

	loaded, err := loadSettings(configtest.Load(t, "[watcher]\ninstructions_file = \"more.md\"\n").Section, configtest.ResolveIn(directory))

	if err != nil || loaded.instructionsFile != filepath.Join(directory, "more.md") {
		t.Fatalf("settings = %+v, error = %v", loaded, err)
	}

	home := t.TempDir()
	t.Setenv("HOME", home)
	if err := os.WriteFile(filepath.Join(home, "more.md"), []byte("More."), 0o600); err != nil {
		t.Fatal(err)
	}

	fromHome, err := loadSettings(configtest.Load(t, "[watcher]\ninstructions_file = \"~/more.md\"\n").Section, configtest.ResolveIn(t.TempDir()))

	if err != nil || fromHome.instructionsFile != filepath.Join(home, "more.md") {
		t.Fatalf("settings = %+v, error = %v", fromHome, err)
	}
}

func TestSettingsRejectAMissingInstructionsFileNamingTheKey(t *testing.T) {
	_, err := loadSettings(configtest.Load(t, "[watcher]\ninstructions_file = \"missing.md\"\n").Section, configtest.ResolveIn(t.TempDir()))

	if err == nil || !strings.Contains(err.Error(), "[watcher] instructions_file") {
		t.Fatalf("error = %v", err)
	}
}

func TestSettingsRejectAnInstructionsFileThatIsADirectory(t *testing.T) {
	directory := t.TempDir()

	_, err := loadSettings(configtest.Load(t, "[watcher]\ninstructions_file = "+strconv.Quote(directory)+"\n").Section, configtest.ResolveIn(t.TempDir()))

	if err == nil || !strings.Contains(err.Error(), "[watcher] instructions_file") {
		t.Fatalf("error = %v", err)
	}
}
