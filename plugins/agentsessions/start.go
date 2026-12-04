package agentsessions

import (
	"fmt"
	"os"
	"strings"
	"sync"
	"time"

	"github.com/ghmeier/pr-tui/internal/plugin"
	"github.com/ghmeier/pr-tui/internal/shell"
	"github.com/ghmeier/pr-tui/plugins/pullrequests"
)

// startCooldown is how long a pull request's session may take to show in the provider's list.
// Until then a second start would open a duplicate.
const startCooldown = 10 * time.Minute

// clock tells the time for the cooldown. Tests replace it.
var clock = time.Now

// sessionStarter opens terminal windows with new sessions. The record of starts is read on the
// update loop and written by commands, so it has a lock.
type sessionStarter struct {
	provider      Provider
	windowCommand []string

	mutex     sync.Mutex
	startedAt map[string]time.Time
}

func newSessionStarter(provider Provider, windowCommand []string) *sessionStarter {
	return &sessionStarter{provider: provider, windowCommand: windowCommand, startedAt: map[string]time.Time{}}
}

type startSessionInput struct {
	PullRequest string `json:"pull_request" jsonschema:"the pull request's URL, as list_pull_requests reports it"`
	Prompt      string `json:"prompt" jsonschema:"what happened and what the session should do"`
}

func (starter *sessionStarter) tool() plugin.Tool {
	return plugin.Tool{
		Name:        "start_session",
		Description: "Opens a new terminal tab with an agent session in the pull request's checkout, for a pull request that needs work and has no live session. Once it exists, use message_session instead.",
		Input:       startSessionInput{},
		Run:         starter.run,
	}
}

func refuseStart(format string, arguments ...any) plugin.ToolResult {
	return plugin.ToolError(fmt.Errorf(format+"; no session was started", arguments...))
}

func (starter *sessionStarter) run(call plugin.ToolCall) plugin.ToolResult {
	input := call.Arguments.(startSessionInput)
	if len(starter.windowCommand) == 0 {
		return refuseStart("set [%s] window_command to the command that opens a terminal window", pluginName)
	}
	prompt := strings.TrimSpace(input.Prompt)
	if prompt == "" {
		return refuseStart("the prompt is empty")
	}
	var row pullrequests.Row
	found := false
	for _, toolRow := range call.Rows(pullrequests.BoardName) {
		if candidate := toolRow.Row.(pullrequests.Row); candidate.PullRequest.URL == input.PullRequest {
			row, found = candidate, true
			break
		}
	}
	if !found {
		return refuseStart("%s is not on the pull request board", input.PullRequest)
	}
	if !row.AgentsMayChange {
		return refuseStart("%s is outside the tiers agents may change: [pull_requests] agent_tiers does not include it", input.PullRequest)
	}
	if startedAt, started := starter.lastStart(input.PullRequest); started && clock().Sub(startedAt) < startCooldown {
		return refuseStart("prs started a session for %s at %s, and it may still be starting", input.PullRequest, startedAt.Format("15:04"))
	}
	return plugin.ToolResult{Command: func() (any, error) { return starter.start(row, prompt) }}
}

func (starter *sessionStarter) lastStart(url string) (time.Time, bool) {
	starter.mutex.Lock()
	defer starter.mutex.Unlock()
	startedAt, started := starter.startedAt[url]
	return startedAt, started
}

func (starter *sessionStarter) start(row pullrequests.Row, prompt string) (any, error) {
	pullRequest := row.PullRequest
	sessions, err := starter.provider.Sessions()
	if err != nil {
		return nil, err
	}
	for _, session := range sessions {
		if worksOnPullRequest(session, pullRequest) {
			return nil, fmt.Errorf("session %s (%s) already works on %s; use message_session with its id; no session was started", session.ID, session.Name, pullRequest.URL)
		}
	}
	if info, err := os.Stat(row.Checkout); err != nil || !info.IsDir() {
		return nil, fmt.Errorf("the checkout %s does not exist; no session was started", row.Checkout)
	}
	name := fmt.Sprintf("%s-%d", pullRequest.Repository.Name, pullRequest.Number)
	fullPrompt := prompt + "\n\n" + fmt.Sprintf("This session was started by prs for %s. To answer prs, call the prs tool reply with session %q.", pullRequest.URL, name)
	commandLine := make([]string, 0, len(starter.windowCommand)+4)
	for _, argument := range starter.windowCommand {
		commandLine = append(commandLine, strings.ReplaceAll(argument, "{directory}", row.Checkout))
	}
	commandLine = append(commandLine, starter.provider.StartCommand(name, fullPrompt)...)
	if _, err := shell.Run(commandLine...); err != nil {
		return nil, fmt.Errorf("opening the window: %w", err)
	}
	starter.mutex.Lock()
	starter.startedAt[pullRequest.URL] = clock()
	starter.mutex.Unlock()
	return map[string]any{"pull_request": pullRequest.URL, "session_name": name, "started": true}, nil
}
