---
module: cue
---

## Motivation

Let a director install one exact local repair under the current policy, then return to the intact take if the result weakens the scene.

## Interface

Use cue.Run. One local identity. No authenticated approvals. Error codes are nonzero error.code results. Use explicitly supplied producer direction only.

## Added

### new:apply
`cue apply ID --reason TEXT` MUST activate a current proposal at a new revision. Return project, revision, id, sha256, actor agent, reason, verification pending and approval pending. Nested next MUST include active_id, reason and point to cue review edit. show ID includes receipt. Retrying the ID returns that receipt unchanged even after undo. A competing or brief-stale choice returns STALE_PROJECT, unknown ID UNKNOWN_OPTION, blank rationale INVALID_REASON. Failures preserve next.

### new:policy
next MUST report policy delegated by default. `cue policy MODE --preference TEXT` sets delegated, consultative or autonomous without changing revision. Reject other modes or blank preference with INVALID_POLICY. In consultative mode apply MUST return PRODUCER_REQUIRED even after favorable notes unless explicitly followed by --producer-choice TEXT (nonblank). Record such a report as actor producer-reported with producer_choice and pending approval. Recheck policy after proposing. Autonomous permits local edits.

### new:render
Before activation Cue MUST match the frozen WAV and a fresh render from stored take and room to the proposed digest. Corrupt take, room or audition blocks activation with DAMAGED_TAKE, DAMAGED_ROOM or DAMAGED_OPTION, preserving next. `cue review edit [START END] --out PATH` MUST freshly render the exact choice using audition bounds, identity and fields with stage edit. Preserve raw review, raw bytes and pending verification.

### new:reverse
`cue undo ID --revision REV --reason TEXT` MUST restore raw at a new revision, remove active_id from next and leave historical ID playback available. A wrong active ID or revision returns STALE_PROJECT without changes. With no active correction review edit returns NO_EDIT. Help MUST explain policy, application and undo.

## Modified

## Removed

## Decisions
