// Package claude is the watcher provider for Claude Code. It is the only place in the watcher
// plugin that runs claude.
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

// cacheDirectory is where the watcher's working directory is made. Tests replace it.
var cacheDirectory = os.UserCacheDir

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
func (provider *provider) Wake(ctx context.Context, prompt string) (watcher.Reply, error) {
	provider.mutex.Lock()
	defer provider.mutex.Unlock()
	if provider.sessionID != "" {
		reply, err := provider.run(ctx, prompt, "--resume")
		if err == nil || !strings.Contains(strings.ToLower(err.Error()), "no conversation found") {
			return reply, err
		}
	}
	provider.sessionID = newSessionID()
	return provider.run(ctx, prompt, "--session-id")
}

// workingDirectory is the directory claude runs in, made if it is missing. It belongs to prs, so
// the hooks and CLAUDE.md of whatever repository prs was started in stay out of the watcher, and
// the same directory lets a later turn find the conversation, because claude looks a conversation
// up by its working directory.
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

// run runs one turn with the flag that names the conversation. The prompt goes on standard input,
// because the lists that --tools and --allowed-tools take would swallow a prompt given as an
// argument, and those flags use the = form for the same reason. Only project settings are read,
// which with the directory above leaves out the person's hooks and plugins, and the prs server
// comes from --mcp-config. The instructions are asked for on every turn, because the person may
// have edited the file they come from. The reply tool is denied because it is how a session answers the
// watcher, and a reply from the watcher itself would wake it again.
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

// toolPrefix is what claude puts before the name of a tool that comes from the prs server.
const toolPrefix = "mcp__prs__"

// streamLine is the part of a line of claude's stream that the provider reads. Each line is one
// JSON object whose type says which of the fields it has.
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

// parseStream reads the tool calls and the final result out of the stream that claude printed.
// Lines that are not JSON objects and types that the provider does not use are skipped, so a
// newer claude that reports more does not break a turn.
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

// compactInput is the arguments of a tool call as compact JSON, or empty when there were none.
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
