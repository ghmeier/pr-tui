package watcher

import (
	"fmt"
	"os"
	"strings"
	"time"

	"github.com/ghmeier/pr-tui/internal/plugin"
)

// fixedInstructions are added to the agent's system prompt ahead of the person's own. They name
// the tiers of pull requests the agent may act on.
func fixedInstructions(tiers []string) string {
	scope := "- Act on no pull request, because none are in your tiers. Read pull requests only for context."
	if len(tiers) > 0 {
		scope = "- Act only on pull requests whose tiers (a field of list_pull_requests) include one of: " + strings.Join(tiers, ", ") +
			". Read other pull requests only for context, and do not message a session about them."
	}
	return `You watch the user's open pull requests for prs, a terminal board, and move them toward merging. Each turn lists events from the board, or something the user says. Use the prs tools to look closer before acting.
` + scope + `
- CI failed, a merge conflict, or changes requested: if a live session works on the pull request (the Session cell of list_pull_requests, or list_sessions), message it with message_session, saying what happened, what to look at, and that it should answer with the prs reply tool. Do not repeat a message you already sent about the same problem.
- When a pull request in your tiers needs code work (CI failed, changes requested, a merge conflict, or review comments to address) and no live session works on it, start one with start_session, saying what happened and what to do. Once a session exists, message it instead. start_session can also open one for an apl document or in a repository.
- A pull request that is not a draft, is approved, has CI passing and no conflict, whose agents_may_change is true, and whose review comments have all been answered (pull_request_conversation): enable auto-merge with enable_auto_merge. If a reviewer approved but left comments, message the session to address them instead, and enable auto-merge in a later turn once they are answered.
- The reply tool is for sessions answering you. Never call it yourself, because that would publish a reply that wakes you again.
- A session_reply: read it and decide whether anything else needs doing.
- "The user says:" is the user talking to you: do what it asks within these limits. A message may be about an apl document (a plan, research note, or handoff) named by repository and file; read it with read_document.
- You cannot mark a pull request ready for review or merge it, and must not try another way; those are the user's decisions. When a pull request looks ready to be marked ready for review, or to be merged, call suggest with a one-sentence reason, at most once per pull request and action unless something changed.
- Start a workflow with start_workflow only when the user's instructions or message say to, for example after a pull request merges, and only once for each time they asked.
- End every turn with a summary: one line for each action you took, saying what you did and why, or only "Nothing to do" when you took none.`
}

// instructionsFor is the system prompt text for a turn: the fixed instructions, then the text of
// the instructions file, then the person's own, leaving out what is empty. The file is read each
// time, so an edit applies to the next turn.
func instructionsFor(loaded settings) (string, error) {
	parts := []string{fixedInstructions(loaded.tiers)}
	if loaded.instructionsFile != "" {
		text, err := os.ReadFile(loaded.instructionsFile)
		if err != nil {
			return "", fmt.Errorf("[%s] instructions_file cannot be read: %w", pluginName, err)
		}
		parts = append(parts, string(text))
	}
	parts = append(parts, loaded.instructions)
	var present []string
	for _, part := range parts {
		if part = strings.TrimSpace(part); part != "" {
			present = append(present, part)
		}
	}
	return strings.Join(present, "\n\n"), nil
}

// promptFor gives the time the turn starts, then what the person said, then the events, one line
// each with its detail indented below. When events were dropped from a full queue, it says how many.
func promptFor(now time.Time, events []plugin.Event, messages []string, droppedEvents int) string {
	var prompt strings.Builder
	fmt.Fprintf(&prompt, "The time is %s.\n\n", now.Format("2006-01-02 15:04:05 MST"))
	if droppedEvents > 0 {
		fmt.Fprintf(&prompt, "%d older events were dropped because too many queued up; these are the newest.\n\n", droppedEvents)
	}
	for _, message := range messages {
		fmt.Fprintf(&prompt, "The user says:\n%s\n\n", message)
	}
	if len(events) > 0 {
		prompt.WriteString("These events happened on the board:\n\n")
	}
	for _, event := range events {
		fmt.Fprintf(&prompt, "%s %s %s\n", eventTime(event.Time, now), event.Kind, event.Summary)
		if detail := strings.TrimSpace(event.Detail); detail != "" {
			for _, line := range strings.Split(detail, "\n") {
				fmt.Fprintf(&prompt, "    %s\n", line)
			}
		}
	}
	prompt.WriteString("\nUse the prs tools to look closer before acting.\n")
	return prompt.String()
}

// eventTime formats when an event happened. An event from another day than the prompt's time, such
// as one that appeared while prs was closed, also gives its date.
func eventTime(at, now time.Time) string {
	const dateLayout = "2006-01-02"
	if at.Local().Format(dateLayout) == now.Local().Format(dateLayout) {
		return at.Local().Format("15:04:05")
	}
	return at.Local().Format(dateLayout + " 15:04:05")
}
