---
title: Review reply events and comments lost on the way to sessions
type: handoff
created: 2026-12-09
tags: [pull-requests, host, agent-sessions]
status: open
updated: 2026-12-09
---

# Review reply events and comments lost on the way to sessions

Continues [the plan](../plan/2026-12-09-review-replies-and-lost-comments.md). Fast-forwarded onto local main (2280f27..00eee34). Not pushed or released.

## What was built

- **Reply events:** plugins/pullrequests/github/timeline.go reads reviews from each pull request's `reviews(last: 10)` list instead of `timelineItems`, because GitHub leaves a thread reply's review out of the timeline. A COMMENTED review with no body whose first comment has `replyTo` is `TimelineDiffReply`, reported as `commented`, "replied on the diff".
- **Question queue:** internal/plugin/model.go keeps the open question in `asked` and later ones in `waiting`. A follow-up question from an answer goes before the waiting ones (`answered`, `askNextWaiting`).
- **CommandFinished.Offered:** the value given to `Selection.RunOffer`, carried through choices and confirmations to the command's finish. commentOutbox matches each finished send to its own comment through it (`handedOff`, keyed by target).

## How the lost comment was diagnosed

- Recipient transcripts are in ~/.claude/projects/<dir>/<session id>.jsonl. A relayed message that arrives mid-turn is a `queue-operation` with reason `absorbed_mid_turn` plus a `queued_command` attachment, not a `user` entry. Count both.
- The watcher's own transcripts are under ~/.claude/projects/-Users-ghmeier-Library-Caches-prs-watcher and record every `message_session` call with its result.
- Every message that left prs in three days arrived, and two relays sent at the same moment both arrived. The lost crawl4ai comment never left prs.

## Gotchas

- `rtk` rewrites the output of `find` and `grep`. Use `rtk proxy find …` when a script parses that output.
- `CommandFinished.Offered` does not survive an offered action's effect that opens an Edit, because Done runs through `selection.Run`. Nothing does that today.

## Next steps

- Push main and tag a release when ready.
- Remove the worktrees review-reply-events and question-queue-and-offer-results with `wt remove`.
