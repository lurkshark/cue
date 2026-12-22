---
module: cue
---

## Motivation

The editor choosing a pause may be different from the one who prepared it.

## Interface

cue apply ID --reason TEXT, cue next, cue history, cue verify. Use two processes.

Use the retained cue.Run or cue.RunWith boundary. See cue-design.md §§ 4, 6, 8, 11.

## Added

### new:apply-frozen-choice-choose
Apply MUST validate project, base revision, exact inputs, renderer, policy, decisions, caller and expiry, then commit the chosen saved operations once and issue a durable receipt without reevaluating scripts. Corresponding full-render frames MUST equal the stereo audition. Keep the source and link the chosen comparison.

### new:apply-frozen-choice-conflict
Reject expired, foreign, stale, altered or unauthorized choices and siblings of a committed choice with explicit reason and fresh-preview guidance. Competing writers can commit only one alternative. A listening note alone MUST NOT invalidate an otherwise applicable plan.

### new:apply-frozen-choice-receipt
A repeated successful apply MUST return that specific historical receipt without reactivating it after newer work. next MUST expose pending choices or the affected verification window after selection. Reject verifying a discarded alternative as the chosen repair.

## Modified

## Removed

## Decisions
