package claude

import (
	"bytes"
	"context"
	"crypto/rand"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"sync"

	"github.com/ghmeier/pr-tui/internal/shell"
	"github.com/ghmeier/pr-tui/internal/ui"
	"github.com/ghmeier/pr-tui/plugins/watcher"
)

func init() {
	watcher.RegisterProvider("claude", func(settings watcher.ProviderSettings) (watcher.Provider, error) {
		return &provider{settings: settings}, nil
	})
}

var cacheDirectory = os.UserCacheDir

var newSessionID = func() string {
	var bytes [16]byte
	_, _ = rand.Read(bytes[:])
	bytes[6] = bytes[6]&0x0f | 0x40
	bytes[8] = bytes[8]&0x3f | 0x80
	return fmt.Sprintf("%x-%x-%x-%x-%x", bytes[0:4], bytes[4:6], bytes[6:8], bytes[8:10], bytes[10:])
}

type provider struct {
	settings watcher.ProviderSettings

	mutex     sync.Mutex
	sessionID string
}

func (provider *provider) Wake(ctx context.Context, prompt string) (watcher.Reply, error) {
	provider.mutex.Lock()
	defer provider.mutex.Unlock()
	if provider.sessionID != "" {
		reply, err := provider.run(ctx, prompt, "--resume")
		// claude reports "no conversation found" when it never saved the session.
		if err == nil || !strings.Contains(strings.ToLower(err.Error()), "no conversation found") {
			return reply, err
		}
	}
	provider.sessionID = newSessionID()
	return provider.run(ctx, prompt, "--session-id")
}

// claude looks a conversation up by its working directory, so every turn runs in the same one.
func workingDirectory() (string, error) {
	cache, err := cacheDirectory()
	if err != nil {
		return "", fmt.Errorf("finding a directory for the watcher to run in: %w", err)
	}
	directory := filepath.Join(cache, "prs", "watcher")
	if err := os.MkdirAll(directory, 0o755); err != nil {
		return "", fmt.Errorf("making the watcher's directory: %w", err)
	}
	return directory, nil
}

// run passes the prompt on standard input, because the lists that --tools and --allowed-tools
// take would swallow it as an argument; those flags use the = form for the same reason.
func (provider *provider) run(ctx context.Context, prompt, sessionFlag string) (watcher.Reply, error) {
	directory, err := workingDirectory()
	if err != nil {
		return watcher.Reply{}, err
	}
	instructions, err := provider.settings.Instructions()
	if err != nil {
		return watcher.Reply{}, err
	}
	servers, err := json.Marshal(map[string]any{
		"mcpServers": map[string]any{"prs": map[string]string{"type": "http", "url": provider.settings.ToolServerURL}},
	})
	if err != nil {
		return watcher.Reply{}, err
	}
	arguments := []string{"claude", "-p", sessionFlag, provider.sessionID, "--model", provider.settings.Model}
	if provider.settings.Effort != "" {
		arguments = append(arguments, "--effort", provider.settings.Effort)
	}
	arguments = append(arguments,
		"--setting-sources=project", "--strict-mcp-config", "--mcp-config="+string(servers), "--allowed-tools=mcp__prs", "--disallowed-tools=mcp__prs__reply", "--tools=",
		"--output-format", "stream-json", "--verbose", "--append-system-prompt", instructions, "--name", "prs-watcher")
	output, err := shell.RunInWithInputContext(ctx, directory, prompt, arguments...)
	if err != nil {
		return watcher.Reply{}, err
	}
	return parseStream(output)
}

const toolPrefix = "mcp__prs__"

type streamLine struct {
	Type    string `json:"type"`
	IsError bool   `json:"is_error"`
	Result  string `json:"result"`
	Message struct {
		// Content is a list of blocks, or a plain string in a message that the user side sent.
		Content json.RawMessage `json:"content"`
	} `json:"message"`
}

type contentBlock struct {
	Type      string          `json:"type"`
	ID        string          `json:"id"`
	Name      string          `json:"name"`
	Input     json.RawMessage `json:"input"`
	ToolUseID string          `json:"tool_use_id"`
	IsError   bool            `json:"is_error"`
}

func parseStream(output []byte) (watcher.Reply, error) {
	var reply watcher.Reply
	// A failure arrives on a later line than its call, so remember where each call went.
	positions := map[string]int{}
	for _, text := range strings.Split(string(output), "\n") {
		var line streamLine
		if err := json.Unmarshal([]byte(strings.TrimSpace(text)), &line); err != nil {
			continue
		}
		switch line.Type {
		case "assistant", "user":
			var blocks []contentBlock
			if err := json.Unmarshal(line.Message.Content, &blocks); err != nil {
				continue
			}
			for _, block := range blocks {
				switch {
				case block.Type == "tool_use":
					positions[block.ID] = len(reply.ToolUses)
					reply.ToolUses = append(reply.ToolUses, watcher.ToolUse{
						Name: strings.TrimPrefix(block.Name, toolPrefix), Input: compactInput(block.Input),
					})
				case block.Type == "tool_result" && block.IsError:
					if position, found := positions[block.ToolUseID]; found {
						reply.ToolUses[position].Failed = true
					}
				}
			}
		case "result":
			if line.IsError {
				if line.Result == "" {
					return watcher.Reply{}, errors.New("claude reported an error without saying what it was")
				}
				return watcher.Reply{}, errors.New(line.Result)
			}
			reply.Text = line.Result
			return reply, nil
		}
	}
	first := ui.FirstLineOfText(string(output))
	if first == "" {
		return watcher.Reply{}, errors.New("claude printed no result")
	}
	return watcher.Reply{}, fmt.Errorf("claude printed no result: %s", first)
}

func compactInput(input json.RawMessage) string {
	var compact bytes.Buffer
	if err := json.Compact(&compact, input); err != nil {
		return ""
	}
	if text := compact.String(); text != "{}" && text != "null" {
		return text
	}
	return ""
}
