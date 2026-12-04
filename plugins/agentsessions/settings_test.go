package agentsessions

import (
	"strings"
	"testing"

	"github.com/ghmeier/pr-tui/internal/config/configtest"
)

func TestSettingsDefaultToTheClaudeProviderAndTheHaikuRelayWhenTheTableIsMissing(t *testing.T) {
	loaded, err := loadSettings(configtest.Load(t, "").Section)

	if err != nil || loaded.providerName != "claude" || loaded.relayModel != "haiku" {
		t.Fatalf("settings = %+v, error = %v", loaded, err)
	}
}

func TestSettingsReadTheProviderAndTheRelayModel(t *testing.T) {
	loaded, err := loadSettings(configtest.Load(t, "[agent_sessions]\nprovider = \"other\"\nrelay_model = \"sonnet\"\n").Section)

	if err != nil || loaded.providerName != "other" || loaded.relayModel != "sonnet" {
		t.Fatalf("settings = %+v, error = %v", loaded, err)
	}
}

func TestSettingsRejectAnEmptyRelayModelNamingTheTableAndKey(t *testing.T) {
	_, err := loadSettings(configtest.Load(t, "[agent_sessions]\nrelay_model = \"\"\n").Section)

	if err == nil || !strings.Contains(err.Error(), "[agent_sessions] relay_model") {
		t.Fatalf("error = %v", err)
	}
}

func TestSettingsReadTheWindowCommandAndLeaveItEmptyByDefault(t *testing.T) {
	configured, err := loadSettings(configtest.Load(t, "[agent_sessions]\nwindow_command = [\"kitty\", \"@\", \"launch\"]\n").Section)
	missing, missingErr := loadSettings(configtest.Load(t, "").Section)

	if err != nil || strings.Join(configured.windowCommand, " ") != "kitty @ launch" {
		t.Fatalf("settings = %+v, error = %v", configured, err)
	}
	if missingErr != nil || len(missing.windowCommand) != 0 {
		t.Fatalf("settings = %+v, error = %v", missing, missingErr)
	}
}

func TestSettingsRejectAWindowCommandWithoutAProgramNamingTheTableAndKey(t *testing.T) {
	for name, value := range map[string]string{"an empty list": "[]", "an empty first entry": `["", "launch"]`} {
		t.Run(name, func(t *testing.T) {
			_, err := loadSettings(configtest.Load(t, "[agent_sessions]\nwindow_command = "+value+"\n").Section)

			if err == nil || !strings.Contains(err.Error(), "[agent_sessions] window_command") {
				t.Fatalf("error = %v", err)
			}
		})
	}
}

func TestSettingsRejectAnUnknownKey(t *testing.T) {
	_, err := loadSettings(configtest.Load(t, "[agent_sessions]\nmodel = \"haiku\"\n").Section)

	if err == nil || !strings.Contains(err.Error(), "model") {
		t.Fatalf("error = %v", err)
	}
}
