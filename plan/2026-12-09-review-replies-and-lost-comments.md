---
title: Review reply events and comments lost on the way to sessions
type: plan
created: 2026-12-09
tags: [pull-requests, agent-sessions, host]
status: active
next_step: Verify and land the review-reply-events and question-queue branches.
updated: 2026-12-09
---

# Review reply events and comments lost on the way to sessions

## Goal

A reply on a diff thread shows up as an event. A comment written on the diff screen and sent to an agent session is never dropped, even when several are written back to back.

## Findings (2026-12-09)

- **Replies:** GitHub stores a reply on a diff thread as a review of its own and leaves that review out of `timelineItems`. Checked on gazebo #21663: review 6267268643 (reply at 19:01) is in `reviews` but not in the timeline. The feed reads only the timeline.
- **Lost comment:** a comment on #21663 about excluding images from crawl4ai's markdown is not on GitHub and not in any session transcript. Everything that left prs in three days arrived, including messages absorbed into a busy session's turn (`absorbed_mid_turn`), and two relays sent at the same moment both arrived. So the loss happens inside prs.
- Two code paths can drop or misreport a comment:
  1. `applyEffect` (internal/plugin/model.go) replaces an open choice or confirmation when another arrives. With the editor in a kitty split, a second comment's "Where should this comment go?" can replace the first's.
  2. `commentOutbox.awaitingOffer` holds one comment. A new comment clears it, and any CommandFinished from any board resolves it, so a failed send can be reported as sent and its text thrown away.

## Approach

### Step 1: branch review-reply-events
- Timeline query: drop PULL_REQUEST_REVIEW from `itemTypes`; read each pull request's `reviews(last: 10)` with `id author state body submittedAt comments(first: 1) { nodes { replyTo { id } } }`.
- New `TimelineDiffReply` kind: a COMMENTED review with an empty body whose first comment has `replyTo`. The feed reports it as `commented` with the verb "replied on the diff".
- Items are listed per pull request in time order.

### Step 2: branch question-queue-and-offer-results
- Host: a choice or confirmation that arrives while one is open waits and is asked after it. A follow-up question that the answer itself returns is asked before the waiting ones.
- Host: `CommandFinished` gains `Offered any`, the value given to `Selection.RunOffer` when the command came from that offer's effect, including through the choice or confirmation that effect asked.
- Outbox: track every handed-off comment by target. Resolve one only from a CommandFinished whose Offered is that comment. A new comment no longer clears the hand-offs.

## Risks

- Threading the offered value through choices touches the host's answer handling; host tests cover the chain through a choice and a confirmation.
- The reviews list is separate from the timeline's ten items, so a busy pull request reports up to twenty items per poll. Acceptable.

## Notes and decisions

- 2026-12-09: The two steps touch separate files, so they run in parallel.
