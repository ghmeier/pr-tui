---
title: Watcher chat, suggestion key, merge events, workflow and session tools
status: open
tags: []
branch: main
created: 2026-12-04
updated: 2026-12-04
---

# Watcher chat, suggestion key, merge events, workflow and session tools

Continues [the plan](../plan/2026-12-04-watcher-chat.md). All six steps landed on main: #35 tool uses, #36 chat, #37 workflow tools, #38 suggestion key, #39 merge events, #40 start_session. Released as v0.7.2.

## What was built

- **Tool uses:** `plugin.Tool.ReadOnly` (served as the MCP readOnlyHint) and `Host.ToolIsReadOnly`. `watcher.Provider.Wake` returns `Reply{Text, ToolUses}`. The Claude provider parses `--output-format stream-json --verbose` (plugins/watcher/claude/claude.go, `parseStream`).
- **Chat:** plugins/watcher/chatscreen.go, opened with `c` on the Watcher board. It reads `loop.conversation()` on every draw and ticks once a second. Turns started only by events, with "Nothing to do" and no acting tool, are hidden (`worthShowing`). The board keeps the paused row and suggestions only.
- **Suggestion key:** `w` on the pull request board (plugins/watcher/suggestions.go, `suggestionAction`).
- **Merge events:** `plugin.Event.Row`. The pull requests plugin turns `left` into `merged`/`closed` after a provider lookup (`reportHowPullRequestsLeft`). The watcher's `inScope` uses `event.Row` and wakes on `merged` only.
- **Workflow tools:** `list_workflows` and `start_workflow` in plugins/workflows/tools.go, gated by `[workflows] agent_workflows` (empty allows none).
- **Sessions:** `start_session` in plugins/agentsessions/start.go, gated by `[agent_sessions] window_command`. `pullrequests.Row` carries `Checkout` and `AgentsMayChange`.

## Gotchas

- The chat's idle filter matches the reply "Nothing to do". The fixed instructions in prompt.go ask for that wording; change both together.
- `start_session` records the start before the window opens and releases it on failure. A started session can take minutes to appear in `claude agents`, so the 10-minute cooldown is the only guard in that time.
- A gazebo session answered a watcher message by sending a cross-session message to an unrelated Claude session instead of calling the prs `reply` tool. If replies keep going missing, look at how the relay addresses the session and at the reply line in the message.
- Several test packages keep their own event recorders. `plugintest.Observe` is the shared screen watcher now.

## Next steps

- Turn the new pieces on in your config: `[agent_sessions] window_command = ["kitty", "@", "launch", "--type=tab", "--cwd={directory}"]`, and `[workflows] agent_workflows` with the workflows the watcher may start, plus watcher instructions saying when (for example "after a gazebo pull request merges, run Run Command with ...").
- `start_session` has not opened a real kitty tab yet; it is covered only by tests with `shell.Run` replaced. Watch the first one.
- v0.7.2 is tagged and released with all of this; upgrade with `brew upgrade --cask prs`.
- A failed lookup after a pull request leaves publishes nothing; consider a retry if merges go unnoticed.
