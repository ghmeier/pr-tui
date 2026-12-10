// Package agentplanstest lists a document on the agent plans board without running apl, for the
// tests of plugins that add actions or columns to that board.
package agentplanstest

import (
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"sync"
	"testing"

	"github.com/ghmeier/pr-tui/internal/shell"
	"github.com/ghmeier/pr-tui/plugins/agentplans"
)

// Plan is the one document that the board lists.
type Plan struct {
	File    string
	Title   string
	Updated string
}

// noAccounts names nobody, because no test of the plans board needs an author's account.
type noAccounts struct{}

func (noAccounts) Logins(string, map[string]string) (map[string]string, error) {
	return map[string]string{}, nil
}

const providerName = "no-accounts"

var registerProviderOnce sync.Once

// List makes the board list the plan in a new checkout named storefront, until the test ends. It
// returns the checkout's path and the [agent_plans] table to put in the configuration file.
func List(t *testing.T, plan Plan) (checkout, settings string) {
	t.Helper()
	registerProviderOnce.Do(func() {
		agentplans.RegisterProvider(providerName, func() (agentplans.Provider, error) { return noAccounts{}, nil })
	})
	checkout = filepath.Join(t.TempDir(), "storefront")
	if err := os.MkdirAll(filepath.Join(checkout, ".apl", filepath.Dir(plan.File)), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(checkout, ".apl", plan.File), []byte("# Sign in\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	listing, err := json.Marshal(map[string]any{"files": []map[string]any{{
		"file": plan.File, "type": "plan", "links": []any{},
		"meta": map[string]any{"title": plan.Title, "status": "active", "tags": []string{}, "updated": plan.Updated},
	}}})
	if err != nil {
		t.Fatal(err)
	}
	original := shell.RunIn
	t.Cleanup(func() { shell.RunIn = original })
	shell.RunIn = func(_ string, arguments ...string) ([]byte, error) {
		switch {
		case arguments[0] == "git":
			return nil, fmt.Errorf("no history")
		case arguments[1] == "types":
			return []byte(`{"types":[{"name":"plan","statuses":["draft","active"]}]}`), nil
		}
		return listing, nil
	}
	return checkout, fmt.Sprintf("[agent_plans]\nprovider = %q\nrepositories = [%q]\n", providerName, checkout)
}
