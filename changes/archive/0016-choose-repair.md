---
module: cue
phase: applied
run: 20261222T043331-ef01541e840291836eac53a3
---

## Motivation

Let a director install one exact local repair under the current policy, then return to the intact take if the result weakens the scene.

## Interface

Use cue.Run. One local identity. No authenticated approvals. Error codes are nonzero error.code results. Use explicitly supplied producer direction only.

## Added

### CUE-044
`cue apply ID --reason TEXT` MUST activate a current proposal at a new revision. Return project, revision, id, sha256, actor agent, reason, verification pending and approval pending. Nested next MUST include active_id, reason and point to cue review edit. show ID includes receipt. Retrying the ID returns that receipt unchanged even after undo. A competing or brief-stale choice returns STALE_PROJECT, unknown ID UNKNOWN_OPTION, blank rationale INVALID_REASON. Failures preserve next.

### CUE-045
next MUST report policy delegated by default. `cue policy MODE --preference TEXT` sets delegated, consultative or autonomous without changing revision. Reject other modes or blank preference with INVALID_POLICY. In consultative mode apply MUST return PRODUCER_REQUIRED even after favorable notes unless explicitly followed by --producer-choice TEXT (nonblank). Record such a report as actor producer-reported with producer_choice and pending approval. Recheck policy after proposing. Autonomous permits local edits.

### CUE-046
Before activation Cue MUST match the frozen WAV and a fresh render from stored take and room to the proposed digest. Corrupt take, room or audition blocks activation with DAMAGED_TAKE, DAMAGED_ROOM or DAMAGED_OPTION, preserving next. `cue review edit [START END] --out PATH` MUST freshly render the exact choice using audition bounds, identity and fields with stage edit. Preserve raw review, raw bytes and pending verification.

### CUE-047
`cue undo ID --revision REV --reason TEXT` MUST restore raw at a new revision, remove active_id from next and leave historical ID playback available. A wrong active ID or revision returns STALE_PROJECT without changes. With no active correction review edit returns NO_EDIT. Help MUST explain policy, application and undo.

## Modified

## Removed

## Decisions
## Audit

No findings; checked CUE-044, CUE-045, CUE-046, CUE-047
## Provenance

- evals 2026-12-22T04:34:18.919115Z agent=manual fireweed=0.3.1 playbook=5e05bacdae954379b468564c11429c5532016e26a7afbcd418f9bdb9441e151c tests=47 failing=4 passing=43
- audit 2026-12-22T04:34:49.714668Z agent=manual fireweed=0.3.1 playbook=af82dfbbb21a41a13c693f48de95ff7540e3b1a20f18c8f6a1a65e0106b7dc96 tests=0 failing=0 passing=0
- impl 2026-12-22T04:35:53.702276Z agent=manual fireweed=0.3.1 playbook=5f856d6bcab308b9ff1a8a7c03b9d2547744112aba81dd30dea8f61ec8062b03 tests=47 failing=0 passing=47

