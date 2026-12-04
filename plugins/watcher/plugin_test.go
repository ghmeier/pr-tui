package watcher

import (
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/ghmeier/pr-tui/internal/plugin/plugintest"
)

func TestSetupFailsWithoutAnMCPAddressSayingWhy(t *testing.T) {
	registerFake(t, newFakeProvider())

	_, err := hostWithWatcher(t, "[watcher]\nprovider = \"fake\"\n")

	expected := "[watcher] needs [mcp] address, because the watcher reads the board through prs's tools"
	if err == nil || !strings.Contains(err.Error(), expected) {
		t.Fatalf("error = %v", err)
	}
}

func TestSetupGivesTheProviderTheModelTheServerAndTheInstructionsWithTheirOwn(t *testing.T) {
	provider := newFakeProvider()
	registerFake(t, provider)
	text := "[watcher]\nprovider = \"fake\"\nmodel = \"opus\"\ninstructions = \"Prefer squash merges.\"\n[mcp]\naddress = \"" + plugintest.FreeAddress(t) + "\"\n"

	host, err := hostWithWatcher(t, text)

	if err != nil {
		t.Fatal(err)
	}
	settings := provider.settings
	if settings.Model != "opus" || settings.ToolServerURL != host.ToolServerURL() {
		t.Fatalf("settings = %+v", settings)
	}
	instructions, err := settings.Instructions()
	if err != nil || !strings.HasPrefix(instructions, fixedInstructions(defaultTiers)) || !strings.HasSuffix(instructions, "Prefer squash merges.") {
		t.Fatalf("instructions = %q, error = %v", instructions, err)
	}
}

func TestInstructionsAreOnlyTheFixedTextWhenThePersonAddsNone(t *testing.T) {
	loaded := settings{tiers: defaultTiers, instructions: "  \n"}

	instructions, err := instructionsFor(loaded)

	if err != nil || instructions != fixedInstructions(defaultTiers) {
		t.Fatalf("instructions = %q, error = %v", instructions, err)
	}
}

func TestFixedInstructionsNameTheTiersTheAgentMayActOn(t *testing.T) {
	instructions := fixedInstructions([]string{"my_drafts", "others"})

	if !strings.Contains(instructions, "include one of: my_drafts, others") || !strings.Contains(instructions, "agents_may_change") {
		t.Fatalf("instructions = %q", instructions)
	}
	if strings.Contains(instructions, "viewer_is_author") {
		t.Fatalf("instructions still rely on authorship: %q", instructions)
	}
}

func TestInstructionsFileComesAfterTheFixedTextAndBeforeTheInstructionsAndIsReadEveryTurn(t *testing.T) {
	provider := newFakeProvider()
	registerFake(t, provider)
	path := filepath.Join(t.TempDir(), "more.md")
	if err := os.WriteFile(path, []byte("Prefer small changes.\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	text := "[watcher]\nprovider = \"fake\"\ninstructions = \"Be brief.\"\ninstructions_file = " + strconv.Quote(path) + "\n[mcp]\naddress = \"" + plugintest.FreeAddress(t) + "\"\n"
	if _, err := hostWithWatcher(t, text); err != nil {
		t.Fatal(err)
	}

	first, firstErr := provider.settings.Instructions()
	os.WriteFile(path, []byte("Prefer large changes."), 0o600)
	second, secondErr := provider.settings.Instructions()
	os.Remove(path)
	_, thirdErr := provider.settings.Instructions()

	if firstErr != nil || first != fixedInstructions(defaultTiers)+"\n\nPrefer small changes.\n\nBe brief." {
		t.Fatalf("first = %q, error = %v", first, firstErr)
	}
	if secondErr != nil || !strings.Contains(second, "Prefer large changes.") || strings.Contains(second, "small") {
		t.Fatalf("second = %q, error = %v", second, secondErr)
	}
	if thirdErr == nil || !strings.Contains(thirdErr.Error(), "[watcher] instructions_file") {
		t.Fatalf("error after the file is gone = %v", thirdErr)
	}
}

func TestEventPublishedOnTheHostWakesTheProvider(t *testing.T) {
	provider := newFakeProvider()
	registerFake(t, provider)
	original := settleDelay
	settleDelay = time.Millisecond
	t.Cleanup(func() { settleDelay = original })
	publisher := &publisherPlugin{}
	text := "[watcher]\nprovider = \"fake\"\n[mcp]\naddress = \"" + plugintest.FreeAddress(t) + "\"\n"
	host, err := hostWithWatcher(t, text, publisher)
	if err != nil {
		t.Fatal(err)
	}
	plugintest.ServeTools(t, host.ToolServerURL(), host.Model())

	publisher.host.Publish(replyEvent("storefront-1: Fixed the test."))

	select {
	case prompt := <-provider.prompts:
		if !strings.Contains(prompt, "storefront-1: Fixed the test.") {
			t.Fatalf("prompt = %q", prompt)
		}
	case <-time.After(5 * time.Second):
		t.Fatal("the provider was never woken")
	}
}
