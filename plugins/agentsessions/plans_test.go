package agentsessions

import (
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"testing"

	"github.com/ghmeier/pr-tui/internal/plugin"
	"github.com/ghmeier/pr-tui/internal/plugin/plugintest"
	"github.com/ghmeier/pr-tui/internal/shell"
	"github.com/ghmeier/pr-tui/plugins/agentplans"
)

// planProvider names nobody, because no test of the plans board needs an author's account.
type planProvider struct{}

func (planProvider) Logins(string, map[string]string) (map[string]string, error) {
	return map[string]string{}, nil
}

var registerPlanProviderOnce sync.Once

const planProviderName = "no-accounts"

// registerPlanProvider makes the agent plans provider selectable for the rest of the test run, and
// returns its name.
func registerPlanProvider() string {
	registerPlanProviderOnce.Do(func() {
		agentplans.RegisterProvider(planProviderName, func() (agentplans.Provider, error) { return planProvider{}, nil })
	})
	return planProviderName
}

// samplePlan is the document that the sessions in these tests mention.
const samplePlan = "plan/2026-11-25-sign-in.md"

// planFixture is a fixture whose agent plans board lists one plan in a checkout named storefront.
func planFixture(t *testing.T) boardFixture {
	t.Helper()
	checkout := filepath.Join(t.TempDir(), "storefront")
	if err := os.MkdirAll(filepath.Join(checkout, ".apl", "plan"), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(checkout, ".apl", samplePlan), []byte("# Sign in\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	listing, err := json.Marshal(map[string]any{"files": []map[string]any{{
		"file": samplePlan, "type": "plan", "links": []any{},
		"meta": map[string]any{"title": "Plan the sign-in form", "status": "active", "tags": []string{}, "updated": "2026-11-25"},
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
	fixture := newBoardFixture()
	fixture.planCheckout = checkout
	return fixture
}

// startOnPlans loads the boards and shows the agent plans board.
func startOnPlans(t *testing.T, fixture boardFixture, provider *fakeProvider) *plugin.Model {
	t.Helper()
	model := fixture.start(t, provider)
	plugintest.Press(t, model, "tab")
	return model
}

// mentioningPlan is a session in the repository that has mentioned the plan.
func mentioningPlan(name, repository string) Session {
	session := onBranch(name, repository, "main")
	session.Documents = []string{samplePlan}
	return session
}

func TestSessionColumnMarksThePlanThatASessionInTheSameRepositoryHasMentioned(t *testing.T) {
	fixture := planFixture(t)
	session := mentioningPlan("storefront-1", fixture.source.Name)

	model := startOnPlans(t, fixture, &fakeProvider{sessions: []Session{session}})

	if line := lineWith(model, "Plan the sign-in form"); !strings.Contains(line, sessionMark) {
		t.Fatalf("line = %q, expected the mark", line)
	}
}

func TestSessionColumnIgnoresASessionThatMentionedThePlanFromAnotherRepository(t *testing.T) {
	fixture := planFixture(t)
	session := mentioningPlan("warehouse-1", "warehouse")

	model := startOnPlans(t, fixture, &fakeProvider{sessions: []Session{session}})

	if line := lineWith(model, "Plan the sign-in form"); line == "" || strings.Contains(line, sessionMark) {
		t.Fatalf("line = %q, expected the plan without the session", line)
	}
}

func TestMessageActionOnAPlanSendsTheEditedTextToTheSession(t *testing.T) {
	fixture := planFixture(t)
	session := mentioningPlan("storefront-1", fixture.source.Name)
	provider := &fakeProvider{sessions: []Session{session}}
	model := startOnPlans(t, fixture, provider)
	edited := fmt.Sprintf("About plan: Plan the sign-in form\nFile: .apl/%s\nRepository: %s\nStatus: active\n\nPlease cover password resets.", samplePlan, fixture.source.Name)
	editor := editorWrites(t, edited)

	plugintest.Press(t, model, "c")

	if len(provider.sent) != 1 || provider.sent[0].session.ID != session.ID || provider.sent[0].text != edited {
		t.Fatalf("sent = %+v, expected %q to %s", provider.sent, edited, session.Name)
	}
	if opened := strings.TrimSuffix(editor.opened[0], "\n\n"); opened != strings.Split(edited, "\n\n")[0] {
		t.Fatalf("editor opened with %q", editor.opened[0])
	}
}
