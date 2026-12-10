package agentplans

import (
	"encoding/json"
	"fmt"
	"slices"
	"strings"
	"testing"

	tea "github.com/charmbracelet/bubbletea"

	"github.com/ghmeier/pr-tui/internal/plugin"
	"github.com/ghmeier/pr-tui/internal/plugin/plugintest"
)

// servedDocuments runs the board over one checkout holding the documents, waits for the board to
// list the first of them, and connects a tool client.
func servedDocuments(t *testing.T, docs ...doc) (*plugintest.ToolClient, string) {
	t.Helper()
	apl := installFakeApl(t, false)
	checkout := apl.newCheckout(t, "storefront", docs...)
	topLevel := fmt.Sprintf("plugins = [\"agent_plans\"]\n[mcp]\naddress = %q\n", plugintest.FreeAddress(t))
	host := hostWithConfiguration(t, topLevel, []plugin.Plugin{&agentPlansPlugin{}}, []string{checkout})
	model := host.Model()
	observed := plugintest.Observe(model)
	t.Cleanup(model.ServeTools())
	program := plugintest.RunProgram(t, observed)
	program.Send(tea.WindowSizeMsg{Width: 160, Height: 40})
	observed.WaitForScreen(t, docs[0].title)
	return plugintest.ConnectTools(t, host.ToolServerURL()), "storefront"
}

func TestReadDocumentReturnsTheTextWithoutFrontMatterAndTheFieldsOfAListedDocument(t *testing.T) {
	signIn := doc{
		file: "plan/2026-12-10-sign-in.md", kind: "plan", title: "Plan the sign-in form", status: "active",
		updated: "2026-12-10", tags: []string{"auth"},
		body: "---\ntitle: Plan the sign-in form\n---\n# Sign in\n\nSee #12 for the design.\n",
	}
	client, repository := servedDocuments(t, signIn)

	text, failed := client.Call(t, "read_document", map[string]any{"repository": repository, "file": signIn.file})

	var read struct {
		Repository   string   `json:"repository"`
		File         string   `json:"file"`
		Type         string   `json:"type"`
		Title        string   `json:"title"`
		Status       string   `json:"status"`
		Tags         []string `json:"tags"`
		Updated      string   `json:"updated"`
		PullRequests []int    `json:"pull_requests"`
		Text         string   `json:"text"`
	}
	if err := json.Unmarshal([]byte(text), &read); failed || err != nil {
		t.Fatalf("read_document = %q, failed = %v, err = %v", text, failed, err)
	}
	if read.Repository != repository || read.File != signIn.file || read.Type != signIn.kind || read.Title != signIn.title ||
		read.Status != signIn.status || read.Updated != signIn.updated || !slices.Equal(read.Tags, signIn.tags) {
		t.Fatalf("read = %+v, expected the fields of %+v", read, signIn)
	}
	if want := "# Sign in\n\nSee #12 for the design.\n"; read.Text != want || !slices.Equal(read.PullRequests, []int{12}) {
		t.Fatalf("text = %q, pull requests = %v", read.Text, read.PullRequests)
	}
}

func TestReadDocumentRefusesADocumentTheBoardDoesNotList(t *testing.T) {
	listed := doc{file: "plan/2026-12-10-sign-in.md", kind: "plan", title: "Plan the sign-in form", updated: "2026-12-10", body: "# Sign in\n"}
	client, repository := servedDocuments(t, listed)
	unlisted := "plan/2026-12-10-unlisted.md"

	text, failed := client.Call(t, "read_document", map[string]any{"repository": repository, "file": unlisted})

	if !failed || !strings.Contains(text, unlisted) {
		t.Fatalf("read_document = %q, failed = %v, expected a refusal that names %s", text, failed, unlisted)
	}
}
