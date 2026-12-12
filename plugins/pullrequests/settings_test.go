package pullrequests

import (
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"github.com/ghmeier/pr-tui/internal/config/configtest"
)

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

func TestSettingsFillsDefaultsWhenTheSectionIsMissingAndReadsTheProviderName(t *testing.T) {
	home := isolateHome(t)

	settings, err := settingsFrom(t, "")
	chosen, chosenErr := settingsFrom(t, "[pull_requests]\nprovider = \"gitlab\"\n")

	if err != nil || chosenErr != nil {
		t.Fatal(err, chosenErr)
	}
	if settings.ProviderName != defaultProviderName || settings.CloneRoot != filepath.Join(home, "git") || len(settings.Order) != 0 {
		t.Fatalf("settings = %+v", settings)
	}
	if chosen.ProviderName != "gitlab" {
		t.Fatalf("provider name = %q", chosen.ProviderName)
	}
}

func TestSettingsExpandsALeadingTildeInCloneRoot(t *testing.T) {
	home := isolateHome(t)

	settings, err := settingsFrom(t, "[pull_requests]\nclone_root = \"~/code\"\n")

	if err != nil || settings.CloneRoot != filepath.Join(home, "code") {
		t.Fatalf("clone root = %q, err = %v", settings.CloneRoot, err)
	}
}

func TestSettingsFindsTheCloneRootFromTheConfigurationDirectoryUnlessItIsAbsolute(t *testing.T) {
	directory := t.TempDir()
	absolute := t.TempDir()
	cases := map[string]string{"clones": filepath.Join(directory, "clones"), absolute: absolute}

	for cloneRoot, expected := range cases {
		settings, err := loadSettings(configtest.Load(t, "[pull_requests]\nclone_root = \""+cloneRoot+"\"\n").Section, configtest.ResolveIn(directory))

		if err != nil || settings.CloneRoot != expected {
			t.Fatalf("clone root = %q, err = %v, expected %q", settings.CloneRoot, err, expected)
		}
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

func TestSettingsSaysWhichTableTheOldProviderKeysMovedTo(t *testing.T) {
	isolateHome(t)
	cases := []struct{ key, line, provider, table string }{
		{"repositories", `repositories = ["a/b"]`, "gitlab", "gitlab"},
		{"review_team", `review_team = "engineering"`, "gitlab", "gitlab"},
		{"repositories", `repositories = ["a/b"]`, "", defaultProviderName},
	}

	for _, c := range cases {
		text := "[pull_requests]\n" + c.line + "\n"
		if c.provider != "" {
			text += "provider = \"" + c.provider + "\"\n"
		}
		_, err := settingsFrom(t, text)

		if err == nil || !strings.Contains(err.Error(), "[pull_requests] "+c.key) || !strings.Contains(err.Error(), "["+c.table+"]") {
			t.Fatalf("error = %v, expected it to say %s now belongs under [%s]", err, c.key, c.table)
		}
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

func TestSettingsAgentTiersRejectAnUnknownNameListingTheValidOnes(t *testing.T) {
	_, err := settingsFrom(t, "[pull_requests]\nagent_tiers = [\"my_drafts\", \"nonsense\"]\n")

	if err == nil || !strings.Contains(err.Error(), "[pull_requests] agent_tiers") || !strings.Contains(err.Error(), strings.Join(TierNames(), ", ")) {
		t.Fatalf("error = %v", err)
	}
}
