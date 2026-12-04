// Package claude is the watcher provider for Claude Code. It is the only place in the watcher
// plugin that runs claude.
package claude

import (
	"crypto/rand"
	"encoding/json"
	"errors"
	"fmt"
	"strings"
	"sync"

	"github.com/ghmeier/pr-tui/internal/shell"
	"github.com/ghmeier/pr-tui/plugins/watcher"
)

func init() {
	watcher.RegisterProvider("claude", func(settings watcher.ProviderSettings) (watcher.Provider, error) {
		return &provider{settings: settings}, nil
	})
}

// newSessionID makes the id of a conversation. Tests replace it.
var newSessionID = func() string {
	var bytes [16]byte
	// Reading from crypto/rand does not fail on the platforms prs supports.
	_, _ = rand.Read(bytes[:])
	bytes[6] = bytes[6]&0x0f | 0x40
	bytes[8] = bytes[8]&0x3f | 0x80
	return fmt.Sprintf("%x-%x-%x-%x-%x", bytes[0:4], bytes[4:6], bytes[6:8], bytes[8:10], bytes[10:])
}

// provider keeps one conversation for the length of a run of prs, so that a turn knows what the
// earlier ones did.
type provider struct {
	settings watcher.ProviderSettings

	mutex sync.Mutex
	// sessionID is empty until the first turn starts a conversation.
	sessionID string
}

// Wake starts the conversation on the first turn and resumes it on the later ones. A turn that
// failed keeps the conversation, except when claude says it never existed, as when the first turn
// failed before saving anything; then the turn starts a new conversation.
func (provider *provider) Wake(prompt string) (string, error) {
	provider.mutex.Lock()
	defer provider.mutex.Unlock()
	if provider.sessionID != "" {
		reply, err := provider.run(prompt, "--resume")
		if err == nil || !strings.Contains(strings.ToLower(err.Error()), "no conversation found") {
			return reply, err
		}
	}
	provider.sessionID = newSessionID()
	return provider.run(prompt, "--session-id")
}

// run runs one turn with the flag that names the conversation. The prompt goes on standard input,
// because the lists that --tools and --allowed-tools take would swallow a prompt given as an
// argument, and those flags use the = form for the same reason.
func (provider *provider) run(prompt, sessionFlag string) (string, error) {
	servers, err := json.Marshal(map[string]any{
		"mcpServers": map[string]any{"prs": map[string]string{"type": "http", "url": provider.settings.ToolServerURL}},
	})
	if err != nil {
		return "", err
	}
	output, err := shell.RunWithInput(prompt,
		"claude", "-p", sessionFlag, provider.sessionID, "--model", provider.settings.Model,
		"--strict-mcp-config", "--mcp-config="+string(servers), "--allowed-tools=mcp__prs", "--tools=",
		"--output-format", "json", "--append-system-prompt", provider.settings.Instructions, "--name", "prs-watcher")
	if err != nil {
		return "", err
	}
	var outcome struct {
		IsError bool   `json:"is_error"`
		Result  string `json:"result"`
	}
	if err := json.Unmarshal(output, &outcome); err != nil {
		line, _, _ := strings.Cut(strings.TrimSpace(string(output)), "\n")
		return "", fmt.Errorf("claude printed something unexpected: %s", line)
	}
	if outcome.IsError {
		if outcome.Result == "" {
			return "", errors.New("claude reported an error without saying what it was")
		}
		return "", errors.New(outcome.Result)
	}
	return outcome.Result, nil
}
