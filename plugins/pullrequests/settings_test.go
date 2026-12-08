package pullrequests

import (
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"github.com/ghmeier/pr-tui/internal/config/configtest"
)

// settingsFrom loads the text as a configuration file and reads the pull request settings
// from it.
func settingsFrom(t *testing.T, text string) (boardSettings, error) {
	t.Helper()
	return loadSettings(configtest.Load(t, text).Section, configtest.ResolveIn(t.TempDir()))
}

func isolateHome(t *testing.T) string {
	t.Helper()
	home := t.TempDir()
	t.Setenv("HOME", home)
	return home
}

func TestSettingsFillsDefaultsWhenTheSectionIsMissing(t *testing.T) {
	home := isolateHome(t)

	settings, err := settingsFrom(t, "")

	if err != nil {
		t.Fatal(err)
	}
	if settings.ProviderName != defaultProviderName || settings.CloneRoot != filepath.Join(home, "git") {
		t.Fatalf("settings = %+v", settings)
	}
}

func TestSettingsReadsTheProviderName(t *testing.T) {
	isolateHome(t)

	settings, err := settingsFrom(t, "[pull_requests]\nprovider = \"gitlab\"\n")

	if err != nil || settings.ProviderName != "gitlab" {
		t.Fatalf("provider name = %q, err = %v", settings.ProviderName, err)
	}
}

func TestSettingsExpandsALeadingTildeInCloneRoot(t *testing.T) {
	home := isolateHome(t)

	settings, err := settingsFrom(t, "[pull_requests]\nclone_root = \"~/code\"\n")

	if err != nil || settings.CloneRoot != filepath.Join(home, "code") {
		t.Fatalf("clone root = %q, err = %v", settings.CloneRoot, err)
	}
}

func TestSettingsFindsARelativeCloneRootFromTheConfigurationDirectory(t *testing.T) {
	directory := t.TempDir()

	settings, err := loadSettings(configtest.Load(t, "[pull_requests]\nclone_root = \"clones\"\n").Section, configtest.ResolveIn(directory))

	if err != nil || settings.CloneRoot != filepath.Join(directory, "clones") {
		t.Fatalf("clone root = %q, err = %v, expected it under %q", settings.CloneRoot, err, directory)
	}
}

func TestSettingsLeavesAnAbsoluteCloneRootAlone(t *testing.T) {
	isolateHome(t)
	absolute := t.TempDir()

	settings, err := settingsFrom(t, "[pull_requests]\nclone_root = \""+absolute+"\"\n")

	if err != nil || settings.CloneRoot != absolute {
		t.Fatalf("clone root = %q, err = %v", settings.CloneRoot, err)
	}
}

func TestSettingsRejectsAnUnknownKeyNamingTheSectionAndTheKey(t *testing.T) {
	isolateHome(t)

	_, err := settingsFrom(t, "[pull_requests]\nclone_rot = \"~/code\"\n")

	if err == nil {
		t.Fatal("expected an error")
	}
	for _, expected := range []string{"[pull_requests]", "clone_rot"} {
		if !strings.Contains(err.Error(), expected) {
			t.Fatalf("error %q should contain %q", err, expected)
		}
	}
}

func TestSettingsReadsTheOrderOfTiersInTheGivenSequence(t *testing.T) {
	isolateHome(t)

	settings, err := settingsFrom(t, "[pull_requests]\norder = [\"others\", \"my_drafts\"]\n")

	if expected := []tier{tierOthers, tierMyDrafts}; err != nil || !slices.Equal(settings.Order, expected) {
		t.Fatalf("order = %v, err = %v, expected %v", settings.Order, err, expected)
	}
}

func TestSettingsLeavesTheOrderEmptyByDefault(t *testing.T) {
	isolateHome(t)

	settings, err := settingsFrom(t, "")

	if err != nil || len(settings.Order) != 0 {
		t.Fatalf("order = %v, err = %v", settings.Order, err)
	}
}

func TestSettingsRejectsAnUnknownTierNamingTheKeyAndListingTheValidNames(t *testing.T) {
	isolateHome(t)

	_, err := settingsFrom(t, "[pull_requests]\norder = [\"my_drafts\", \"mine\"]\n")

	if err == nil {
		t.Fatal("expected an error")
	}
	expected := []string{"[pull_requests] order", `"mine"`}
	for _, name := range allTiers {
		expected = append(expected, string(name))
	}
	for _, text := range expected {
		if !strings.Contains(err.Error(), text) {
			t.Fatalf("error %q should contain %q", err, text)
		}
	}
}

func TestSettingsRejectsARepeatedTierNamingTheKeyAndTheTier(t *testing.T) {
	isolateHome(t)

	_, err := settingsFrom(t, "[pull_requests]\norder = [\"others\", \"my_drafts\", \"others\"]\n")

	if err == nil || !strings.Contains(err.Error(), "[pull_requests] order") || !strings.Contains(err.Error(), `"others"`) {
		t.Fatalf("error = %v", err)
	}
}

func TestSettingsIgnoresTheTablesOfOtherPackages(t *testing.T) {
	isolateHome(t)

	_, err := settingsFrom(t, "[another_package]\nsetting = 1\n")

	if err != nil {
		t.Fatal(err)
	}
}

func TestSettingsSaysWhichTableTheOldProviderKeysMovedTo(t *testing.T) {
	isolateHome(t)
	cases := map[string]string{
		"repositories": `repositories = ["a/b"]`,
		"review_team":  `review_team = "engineering"`,
	}

	for key, line := range cases {
		_, err := settingsFrom(t, "[pull_requests]\nprovider = \"gitlab\"\n"+line+"\n")

		if err == nil || !strings.Contains(err.Error(), "[pull_requests] "+key) || !strings.Contains(err.Error(), "[gitlab]") {
			t.Fatalf("error = %v, expected it to say %s now belongs under [gitlab]", err, key)
		}
	}
}

func TestSettingsNamesTheDefaultProviderTableForTheOldKeysWhenNoneIsChosen(t *testing.T) {
	isolateHome(t)

	_, err := settingsFrom(t, "[pull_requests]\nrepositories = [\"a/b\"]\n")

	if err == nil || !strings.Contains(err.Error(), "["+defaultProviderName+"]") {
		t.Fatalf("error = %v, expected it to name [%s]", err, defaultProviderName)
	}
}

func TestSettingsAgentTiersDefaultToTheViewersOwnPullRequests(t *testing.T) {
	settings, err := settingsFrom(t, "")

	expected := []tier{tierMyDrafts, tierMyAwaitingReview, tierMyReviewed}
	if err != nil || !slices.Equal(settings.AgentTiers, expected) {
		t.Fatalf("agent tiers = %v, err = %v", settings.AgentTiers, err)
	}
}

func TestSettingsAgentTiersReadAListWithOverlappingTiers(t *testing.T) {
	settings, err := settingsFrom(t, "[pull_requests]\nagent_tiers = [\"my_drafts\", \"others\", \"others_drafts\"]\n")

	if err != nil || !slices.Equal(settings.AgentTiers, []tier{tierMyDrafts, tierOthers, tierOthersDrafts}) {
		t.Fatalf("agent tiers = %v, err = %v", settings.AgentTiers, err)
	}
}

func TestSettingsAgentTiersAllowAnEmptyListMeaningNothingMayBeChanged(t *testing.T) {
	settings, err := settingsFrom(t, "[pull_requests]\nagent_tiers = []\n")

	if err != nil || len(settings.AgentTiers) != 0 {
		t.Fatalf("agent tiers = %v, err = %v", settings.AgentTiers, err)
	}
}

func TestSettingsAgentTiersRejectAnUnknownOrRepeatedNameListingTheValidOnes(t *testing.T) {
	for _, list := range []string{"[\"my_drafts\", \"nonsense\"]", "[\"others\", \"others\"]"} {
		_, err := settingsFrom(t, "[pull_requests]\nagent_tiers = "+list+"\n")

		if err == nil || !strings.Contains(err.Error(), "[pull_requests] agent_tiers") || !strings.Contains(err.Error(), strings.Join(TierNames(), ", ")) {
			t.Fatalf("list %s: error = %v", list, err)
		}
	}
}
