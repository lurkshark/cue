---
module: cue
---

## Motivation

Hearing a finished scene never implied human approval of every component.

## Interface

cue status [SCENE], cue decide TARGET TOKEN approve|revise|note --reason TEXT --actor ACTOR, cue history [TARGET]. Initial targets script:ID, voice:ID, take:ID, scene:ID.

Have two reviewers read the same token. Approve once, then reject revision using the older token without appending an event. A fresh note advances the decision token while retaining approval. Repeat with unrelated targets.

Use the retained cue.Run or cue.RunWith boundary. See cue-design.md §§ 7–10.

## Added

### new:review-ledger-targets
Expose independent revision tokens, blockers and pending, approved, revision-requested and stale states. An approval MUST bind only its target and current inputs. Reject approval of an incomplete or damaged target. Require upstream readiness for component scene approval. Bind each token to the target, current inputs and latest event for that target. Atomically reject an intervening decision or note even on unchanged content. Events elsewhere leave it valid.

### new:review-ledger-history
Persist actor, attribution source, target, token, action, rationale and chronology. A note MUST leave an earlier approval in force. A revision request MUST surface on resume. Distinguish an agent reporting a producer choice from authenticated human approval. Reject stale tokens, missing reasons and identity claims outside authority.

### new:review-ledger-invalidation
A changed line MUST retire coverage of the affected script, dependent selection and scene without changing unaffected voice decisions or other scenes. Changing listening-only evidence may warrant review but MUST preserve matched audio. Prior versions and their decisions stay inspectable.

## Modified

## Removed

## Decisions
