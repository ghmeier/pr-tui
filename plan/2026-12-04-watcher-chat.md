---
title: Watcher chat, suggestion key, merge events, and workflow tools
status: draft
tags: [watcher, workflows, host]
created: 2026-12-04
updated: 2026-12-04
---

# Watcher chat, suggestion key, merge events, and workflow tools

Follows [the watcher plan](2026-12-03-watcher.md) and [its handoff](../handoff/2026-12-04-watcher.md), from the first day of using the watcher.

## Goal

- On the pull request board, a pull request with a 💡 opens the watcher's suggestion and its reason with one key.
- The watcher is a chat: your messages and its replies, with the actions it took and why, newest at the bottom, typed into in place. What woke it is not shown.
- The watcher learns when one of your pull requests merged, and can start a GitHub Actions workflow you allowed, for example a management command after a merge.

## Approach

### Actions a turn took (host and provider)

- `plugin.Tool` gains `ReadOnly bool`: the tool only reads. The tool server sends it as the MCP `readOnlyHint` annotation. `list_pull_requests`, `pull_request_conversation`, `list_sessions`, and later `list_workflows` set it.
- `Host.ToolIsReadOnly(name string) bool` answers for a tool by name, for the watcher's chat. Unknown names are not read-only.
- `watcher.Provider` becomes `Wake(prompt string) (Reply, error)` with

  ```go
  type Reply struct {
      Text     string
      ToolUses []ToolUse // in the order they were called
  }
  type ToolUse struct {
      Name   string // the prs tool's own name, without any agent's prefix
      Input  string // the arguments as compact JSON
      Failed bool   // the tool returned an error
  }
  ```

- The Claude provider runs with `--output-format stream-json --verbose` and reads one JSON object per line: `assistant` messages give `tool_use` blocks (`id`, `name`, `input`), `user` messages give `tool_result` blocks (`tool_use_id`, `is_error`), and the `result` line gives the text and `is_error`. It strips `mcp__prs__` from names. Checked by hand on 2026-12-04.
- The fixed instructions end with: one line per action taken and why, or "Nothing to do".

### Chat (watcher plugin)

- `turn` keeps `messages []string` (what you said), `reply`, `toolUses`, `failure`. `wokenBy` and the Woken by column go away; the prompt stays only in the Events board.
- A chat screen, opened by `c` on the Watcher board (`WithoutRow`), replaces the editor for messages. It draws, oldest first: each turn's messages as "You", then the watcher's reply as markdown with its acting tool uses below it (name and a short form of the input; failed ones marked), or the failure. Turns started only by events whose reply is "Nothing to do" and that used no acting tool are left out. Queued messages show as "You" with "waiting"; while a turn runs, "Watcher is working…". A `bubbles/textinput` at the bottom sends on enter; esc closes. It reads the loop's state in `View`, so a finished turn appears without its own message plumbing. Scrolls with the shared viewport, following the bottom until the person scrolls up.
- The Watcher board keeps the paused row and suggestions only. Columns: Time, Pull request (the suggestion's label), Summary.

### Suggestion key (watcher plugin, on the pull request board)

- `host.AddAction(pullrequests.BoardName, …)` with key `w`, label "watcher suggestion", `Applies` only to rows with a suggestion. Opens the existing detail screen with every suggestion for that pull request.

### Merge events (host and pull requests)

- `plugin.Event` gains `Row Row`: the row the event is about as last seen, set by the reporter when it has one. For update-loop subscribers only; the Events board and tools ignore it. The pull request board's `Changes` sets it on every event, and on `left` it is the previous row.
- `pullrequests.PullRequest` gains `Merged bool`, set by the GitHub provider from `state` in the single pull request query.
- The pull requests plugin subscribes to its own `left` events and, in a command, calls `provider.PullRequest` on the event's row, then publishes `merged` or `closed` (new kinds `EventMerged`, `EventClosed`) with the same row. A failed lookup publishes nothing more.
- The watcher's `inScope` uses `event.Row` when it is set, so a merged pull request in its tiers wakes it. `isInteresting` drops `left` and `closed` and keeps `merged`. Suggestions still clear on `left`.

### Workflow tools (workflows plugin)

```toml
[workflows]
repositories = ["acme/storefront"]
# Workflows an agent may start, by name or file base name. Empty, the default, allows none.
agent_workflows = ["migrate.yml"]
```

- `list_workflows` (read-only): every manually startable workflow in the configured repositories, with repository, name, file, default branch, inputs (name, description, required, default, kind, options), and `agents_may_start`.
- `start_workflow` with input `{repository, workflow, branch?, inputs?}`: finds the workflow, refuses one not in `agent_workflows`, one not startable by hand, a missing required input, an unknown input, or a choice outside its options, each with a plain error that says nothing was started. Branch defaults to the workflow's default branch. Calls `provider.StartWorkflow`.
- The watcher's fixed instructions add: start a workflow only when the person's instructions or message say to, for example after a pull request merges.

## Steps

1. **watcher-tool-uses**: `Tool.ReadOnly`, the MCP annotation, `Host.ToolIsReadOnly`, `Reply`/`ToolUse`, the stream-json Claude provider, `turn` keeping messages and tool uses, the new summary instruction. Verify: tests; a live turn in tmux whose tool uses are right.
2. **watcher-chat**: the chat screen, the board without turn rows or Woken by, `c` opens the chat. Verify: tests through the real host with a fake provider; looking at the screen in tmux.
3. **watcher-suggestion-key**: `w` on the pull request board. Verify: plugin test.
4. **pull-request-merged-events**: `Event.Row`, `Merged`, `merged`/`closed` events, the watcher's scope. Verify: host, plugin, and provider tests.
5. **workflow-agent-tools**: `agent_workflows`, `list_workflows`, `start_workflow`, the instruction line, README and starter file. Verify: settings and tool tests; `--once`.

Steps run in this order; each touches the watcher package.

## Risks

- Stream-json shape changing between claude versions. Step 1 parses only the fields above and ignores other lines, and the shape was checked by hand first.
- The chat screen redrawing on its own. If `View` reading the loop's state is not enough because no message arrives when a turn finishes, the watcher's subscriber already returns a command on `watcher_turn`; that triggers a redraw.
- Starting workflows is a real action. Nothing is startable unless `agent_workflows` names it.

## Notes and decisions

- 2026-12-04: The person chose a key over a section in the description screen, a chat screen over turning the tab into the chat, and workflows over arbitrary commands.
