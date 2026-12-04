package watcher

import (
	"strings"
	"testing"
	"time"

	"github.com/ghmeier/pr-tui/internal/plugin/plugintest"
	"github.com/ghmeier/pr-tui/plugins/pullrequests"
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
	if !strings.HasPrefix(settings.Instructions, fixedInstructions) || !strings.HasSuffix(settings.Instructions, "Prefer squash merges.") {
		t.Fatalf("instructions = %q", settings.Instructions)
	}
}

func TestInstructionsAreOnlyTheFixedTextWhenThePersonAddsNone(t *testing.T) {
	if instructionsWith("  \n") != fixedInstructions {
		t.Fatalf("instructions = %q", instructionsWith("  \n"))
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

	publisher.host.Publish(pullRequestEvent(pullrequests.EventApproved, "acme/storefront#1: approved"))

	select {
	case prompt := <-provider.prompts:
		if !strings.Contains(prompt, "acme/storefront#1: approved") {
			t.Fatalf("prompt = %q", prompt)
		}
	case <-time.After(5 * time.Second):
		t.Fatal("the provider was never woken")
	}
}
