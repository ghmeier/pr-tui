---
title: Keyed choices and watcher messages
status: open
tags: [host, watcher]
branch: main
created: 2026-12-10
updated: 2026-12-10
---
# Keyed choices and watcher messages

Continues [the plan](../plan/2026-12-10-keyed-choices-and-watcher-messages.md). Both steps are open
as pull requests: #46 (keyed choices, against main) and #47 (watcher messages, stacked on #46).

## What was built

- **Keyed choices** (#46): `plugin.ChoiceOption{Key, Label}` replaces the plain labels in
  `Choice.Options`. Key resolution is `(*Choice).shownOptions` in internal/plugin/view.go: explicit
  keys first, a repeated key or `esc` falls back to a number, keyless options take 1 to 9 around
  numbers already held. Menus ignore keys. `plugin.UnkeyedOptions` builds label-only options.
- An action with `Takes` set now uses `Key` as its key in the choice that offers it, and
  `Selection.Offers` returns `[]ChoiceOption`. The board never binds that key.
- Keys: merge `m`/`a`; review `a`/`r`/`c`; comment destination `p`/`r`/`s`/`w`; re-run `f`/`a`;
  plan status by first free letter (`statusOptions` in plugins/agentplans/status.go); sessions
  stay numbered.
- **Watcher messages** (#47): plugins/watcher/messages.go adds `C` "message watcher" on the pull
  request board and the `w` "send to watcher" comment offer. The shared text is
  `PullRequest.MessagePrefill` and `Comment.Message` in plugins/pullrequests/types.go.

## Gotchas

- An offered action must do its work in `Effect.Command`: the comment outbox drops its kept text
  only on the `CommandFinished` for the offer.
- Two plugins offering the same key both stay reachable, but the later one gets a number. Pick a
  distinct key for a new offer.
- `plugintest` cannot import `internal/plugin` (cycle through internal/plugin's tests), so the four
  editor-replacing test helpers stay per package.
- The fake pull request provider has no `Description` or `Conversation`, so screen-level offer
  tests use a probe screen.

## Next steps

- #46 and #47 are merged (main at bb96c64).
- Tag a patch release once both land; upgrade with `brew upgrade --cask prs`.

## Follow-up: sessions and the watcher on plans

[Plan](../plan/2026-12-10-sessions-and-watcher-on-plans.md). Pull requests #48 (🤖 and `c` on the agent
plans board, `Selection.ActionLabel`, `documents` in `list_sessions`) and #49 (`C` on plans,
`read_document`), stacked. Merge #48 first and point #49 at main before deleting its branch.
- A selection carries all of the board's actions now; `Offers` and `ActionLabel` filter them.
- The document screen forwards `c` and `C` to the board and shows them only when they apply.
- `agentplanstest.List` stands up the plans board in another package's tests.
