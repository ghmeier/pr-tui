package watcher

import (
	"fmt"
	"strings"
	"time"

	"github.com/ghmeier/pr-tui/internal/plugin"
)

// fixedInstructions are added to the agent's system prompt ahead of the person's own.
const fixedInstructions = `You watch the user's open pull requests for prs, a terminal board, and move them toward merging. Each turn lists events from the board. Use the prs tools to look closer before acting.
- CI failed, a merge conflict, or changes requested: if a live session works on the pull request (the Session cell of list_pull_requests, or list_sessions), message it with message_session, saying what happened, what to look at, and that it should answer with the prs reply tool. Do not repeat a message you already sent about the same problem.
- A pull request where viewer_is_author is true, that is not a draft, is approved, has CI passing and no conflict, and whose review comments have all been answered (pull_request_conversation): enable auto-merge with enable_auto_merge. If a reviewer approved but left comments, message the session to address them instead, and enable auto-merge in a later turn once they are answered.
- The reply tool is for sessions answering you. Never call it yourself, because that would publish a reply that wakes you again.
- A session_reply: read it and decide whether anything else needs doing.
- Never act on pull requests where viewer_is_author is false, except to read them.
- You cannot mark a pull request ready for review or merge it, and must not try another way; those are the user's decisions. When a pull request looks ready to be marked ready for review, or to be merged, call suggest with a one-sentence reason, at most once per pull request and action unless something changed.
- End every turn with a summary whose first line is one sentence on what you did, or "Nothing to do".`

// instructionsWith is the system prompt text for a provider: the fixed instructions, then the
// person's, when there are any.
func instructionsWith(additional string) string {
	additional = strings.TrimSpace(additional)
	if additional == "" {
		return fixedInstructions
	}
	return fixedInstructions + "\n\n" + additional
}

// promptFor gives the time the turn starts, then what the person said, then the events, one line
// each with its detail indented below.
func promptFor(now time.Time, events []plugin.Event, messages []string) string {
	var prompt strings.Builder
	fmt.Fprintf(&prompt, "The time is %s.\n\n", now.Format("2006-01-02 15:04:05 MST"))
	for _, message := range messages {
		fmt.Fprintf(&prompt, "The user says:\n%s\n\n", message)
	}
	if len(events) > 0 {
		prompt.WriteString("These events happened on the board:\n\n")
	}
	for _, event := range events {
		fmt.Fprintf(&prompt, "%s %s %s\n", event.Time.Local().Format("15:04:05"), event.Kind, event.Summary)
		if detail := strings.TrimSpace(event.Detail); detail != "" {
			for _, line := range strings.Split(detail, "\n") {
				fmt.Fprintf(&prompt, "    %s\n", line)
			}
		}
	}
	prompt.WriteString("\nUse the prs tools to look closer before acting.\n")
	return prompt.String()
}
