package watcher

import (
	"strings"
	"testing"

	"github.com/ghmeier/pr-tui/internal/config/configtest"
)

func TestSettingsDefaultWhenTheTableIsMissing(t *testing.T) {
	loaded, err := loadSettings(configtest.Load(t, "").Section)

	if err != nil || loaded != (settings{providerName: "claude", model: "sonnet", maxTurnsPerHour: 30}) {
		t.Fatalf("settings = %+v, error = %v", loaded, err)
	}
}

func TestSettingsReadEveryKey(t *testing.T) {
	text := "[watcher]\nprovider = \"other\"\nmodel = \"opus\"\nmax_turns_per_hour = 5\ninstructions = \"Be brief.\"\n"

	loaded, err := loadSettings(configtest.Load(t, text).Section)

	if err != nil || loaded != (settings{providerName: "other", model: "opus", maxTurnsPerHour: 5, instructions: "Be brief."}) {
		t.Fatalf("settings = %+v, error = %v", loaded, err)
	}
}

func TestSettingsRejectAnEmptyModelNamingTheTableAndKey(t *testing.T) {
	_, err := loadSettings(configtest.Load(t, "[watcher]\nmodel = \"\"\n").Section)

	if err == nil || !strings.Contains(err.Error(), "[watcher] model") {
		t.Fatalf("error = %v", err)
	}
}

func TestSettingsRejectFewerThanOneTurnPerHourNamingTheTableAndKey(t *testing.T) {
	for _, value := range []string{"0", "-3"} {
		_, err := loadSettings(configtest.Load(t, "[watcher]\nmax_turns_per_hour = "+value+"\n").Section)

		if err == nil || !strings.Contains(err.Error(), "[watcher] max_turns_per_hour") {
			t.Fatalf("value %s: error = %v", value, err)
		}
	}
}

func TestSettingsRejectAnUnknownKey(t *testing.T) {
	_, err := loadSettings(configtest.Load(t, "[watcher]\nturns = 3\n").Section)

	if err == nil || !strings.Contains(err.Error(), "turns") {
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

func TestNewProviderRejectsAnUnknownNameNamingTheKeyAndTheSupportedProviders(t *testing.T) {
	registerFake(t, newFakeProvider())

	_, err := newProvider("other", ProviderSettings{})

	if err == nil || !strings.Contains(err.Error(), "[watcher] provider") || !strings.Contains(err.Error(), `"other"`) || !strings.Contains(err.Error(), "fake") {
		t.Fatalf("error = %v", err)
	}
}

func TestRegisteringAProviderNameTwiceIsAProgrammingError(t *testing.T) {
	registerFake(t, newFakeProvider())
	defer func() {
		if recover() == nil {
			t.Fatal("expected a panic")
		}
	}()

	RegisterProvider("fake", func(ProviderSettings) (Provider, error) { return newFakeProvider(), nil })
}
