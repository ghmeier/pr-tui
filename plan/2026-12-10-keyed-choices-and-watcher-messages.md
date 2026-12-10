---
title: Keyed choices and messages to the watcher
type: plan
status: completed
created: 2026-12-10
next_step: Merge #46, then #47 (it retargets to main)
tags: [host, watcher]
updated: 2026-12-10
---

# Keyed choices and messages to the watcher

## Goal

- Every status-line choice picks an option with a fixed key, so the same option always has the
  same key whatever else is offered. Unavailable options stay hidden, as now.
- On any pull request, the person can message the watcher about it: `C` on the pull request
  board opens the editor, and "send to watcher" is offered wherever a diff or description comment
  asks where to go. Offered always, whether or not an agent session works on the pull request.

## Approach

### Keyed choices (host)

`internal/plugin`:

```go
// ChoiceOption is one option of a choice.
type ChoiceOption struct {
	// Key picks the option. Without one, the option gets the next free number from 1.
	Key   string
	Label string
}

type Choice struct {
	Question string
	Options  []ChoiceOption // was []string
	Current  string         // a Label
	Cancel   func() Effect
	Menu     bool           // a menu ignores keys, as now
	Pick     func(label string) Effect
}
```

- Assignment, done once when the choice opens: explicit keys first; an option whose key an earlier
  option already holds, or whose key is `esc`, is treated as keyless; keyless options get `1`…`9`
  in order, skipping numbers already held. Keyless options past nine are not shown, as now.
- The status line reads `f re-run failed jobs  a re-run all jobs  esc cancel`.
- `Action.Key` on an action that takes a value (`Takes` set) becomes the key that picks it in a
  choice that offers it. The board never binds it (runBoardAction already skips `Takes` actions).
  `Selection.Offers` returns `[]ChoiceOption`.

Keys at each call site:

| Choice | Options and keys |
| --- | --- |
| Merge (`m`) | `m` merge now (squash), `a` enable / disable auto-merge |
| Review (`a`) | `a` approve, `r` request changes, `c` comment |
| Comment destination | `p` post to pull request, `r` add to review, `s` send to agent session, `w` send to watcher |
| Re-run a workflow run | `f` re-run failed jobs, `a` re-run all jobs |
| Plan status (`s`) | first letter of each status not taken by an earlier status in the type's list: plan `d a c r`, research `d f a`, handoff `o p c` |
| Which session | numbers, since session names come and go |
| Request reviewer (`t`) | menu, unchanged |

### Messages to the watcher

- Move `pullRequestPrefill` and `commentMessage`/`commentLines` out of `plugins/agentsessions`
  into `plugins/pullrequests` as `PullRequest.MessagePrefill()` and `Comment.Message()`, so the
  watcher and the sessions plugin send the same text.
- The watcher adds to the pull request board, when it is enabled:
  - `C` "message watcher": the editor opens on the prefill; saving it unchanged or empty sends
    nothing; otherwise `loop.sendMessage(text)`.
  - An offer `Takes: CommentKind`, `Key: "w"`, `Label: "send to watcher"`, which sends
    `comment.Message()`. It sends inside `Effect.Command`, so the comment outbox gets its
    `CommandFinished` and drops the kept text.
  - When the watcher is paused, the notice says the message waits until it resumes.
- No new configuration.

## Steps

1. **Keyed choices** (done: pull request #46, branch `keyed-choices`, from `main`). Host type and assignment, the offer
   key, every call site above, README lines that say "press its number". Tests in
   `internal/plugin`: an option keeps its key when an earlier option is missing; keyless options
   are numbered; a repeated key falls back to a number; an offer carries its action's key.
   Verified with `make test`, `go vet`, `gofmt`, and `--once`.
2. **Watcher messages** (done: pull request #47, branch `watcher-messages`, from step 1). The move into `pullrequests`,
   the `C` action, the offer, README rows for `C` and the comment destination. Tests through the
   real host with a fake provider: `C` sends the edited text to the loop, an unchanged text sends
   nothing, the offer appears in the comment destination choice under `w`.

## Risks

- Changing `Choice.Options` touches every plugin at once; step 1 is one branch so the tree always
  builds.
- Two plugins could offer the same key; the fallback to a number keeps both reachable.

## Notes and decisions

- 2026-12-10: The user chose to offer the watcher always rather than only without a session, and
  `C` for the board key.
- 2026-12-10: Keyed choices is in pull request #46. The setup check that refused a key on an
  action that takes a value was removed, because that key is now how an offer gets its key.
  `plugin.UnkeyedOptions` builds label-only options for menus and the session choice.
- 2026-12-10: Watcher messages is in pull request #47, stacked on #46. The editor rule "empty or
  unchanged sends nothing" is repeated in the watcher and agent sessions plugins; sharing it would
  need host API for one line. The watcher's comment offer is tested through a probe screen, because
  the fake pull request provider cannot drive the real diff and description screens.
