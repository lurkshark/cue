---
module: cue
---

## Motivation

A director who knows the correct local repair should be able to apply it without storing alternatives.

## Interface

Hosted scene.edit.audio, scene.set_edit(audio, issue=...), scene.mix.render() and cue run --apply. Use a reversible repair under the configured policy.

For multiple issues, use project.link_repair(id, version) for each affected defect. A single issue= argument can bind the current version. Use the shared check for any operation persisting a correction. Try an omitted link, changed evidence, an unauthorized decision and an unrelated scene. A private preview may be heard before choosing.

Use the retained cue.Run or cue.RunWith boundary. See cue-design.md §§ 4, 6, 8, 11.

## Added

### new:stage-performance-stage
Expose raw and active edit separately. Staging a replacement MUST update duration, mix, impact and timing immediately. A prior render value remains immutable. Validate source ownership. Allow private audition without a remedy decision. A preview never establishes authority or verification.

### new:stage-performance-adopt
Apply MUST commit the exact staged edit with provenance, keep originals and require rechecking its affected ranges. master and review MUST resolve the new version after restart. A linked verification must cite its current edited result. A stale source or changed policy blocks the commit.

### new:stage-performance-authority
Before persisting a repair, Cue MUST derive affected unresolved issues from the scene, source and changed spans. Include shifted audio and issues awaiting verification. Require every affected issue’s current edit decision, actor authority, matching policy and intact evidence. Reject missing, unrelated or invalid links atomically. If scope is uncertain, identify the ambiguity and request clarification. Permit clearly unrelated work. Consultative corrections require a recorded producer choice.

## Modified

## Removed

## Decisions
