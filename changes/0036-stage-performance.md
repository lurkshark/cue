---
module: cue
---

## Motivation

A director who knows the correct local repair should be able to apply it without storing alternatives.

## Interface

Hosted scene.edit.audio, scene.set_edit(audio, issue=...), scene.mix.render() and cue run --apply. Use a reversible repair under the configured policy.

Use the retained cue.Run or cue.RunWith boundary. See cue-design.md §§ 4, 6, 8, 11.

## Added

### new:stage-performance-stage
Expose raw and active edit separately. Staging a replacement MUST update duration, mix, impact and timing immediately. A prior render value remains immutable. Validate source ownership and the current selected remedy when linking an issue. Reject unresolved, wrong-scene and unauthorized links.

### new:stage-performance-adopt
Apply MUST commit the exact staged edit with provenance, keep originals and require rechecking its affected ranges. master and review MUST resolve the new version after restart. A linked verification must cite its current edited result. A stale source or changed policy blocks the commit.

## Modified

## Removed

## Decisions
