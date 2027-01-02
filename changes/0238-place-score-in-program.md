---
module: cue
---

## Motivation

The same theme may bridge a join or play after the credits. A scene edit must not restart a transition or detach it from the chosen take.

## Interface

Allow `program.place(piece, id=..., ...)` with the same timing, treatment, occurrence and history operations as other program sounds. Expose project-wide uses through `piece.uses()` with scope, placement ID, anchor and resolved range or reason. Keep absolute and scene-relative positions distinct.

## Added

### new:program-score
A linked program placement MUST follow its piece selection and edit with its own timing and treatment, obey scene joins and retirement, loop against the chapter timeline and extend delivery through its tail. Reject a disabled score. Missing or incompatible audio identifies the piece and placement. Program-only music never enters a scene stem.

### new:program-score-history
Piece uses MUST include staged scene and program placements, plus required cues awaiting placement. Keep committed history, exports, restored arrangements and candidates tied to the take and edit captured at that time. Changing the selection or shared edit lists live program uses in impact. Preserve fixed audio even when it came from that piece.

### new:program-score-policy
Changing a shared selection or edit MUST recheck program and scene issues and producer authority over every affected use at apply. A newly conflicting use or missing choice prevents partial updates. Reopen affected checks and listening ranges under the ordinary rules. Leave unrelated scenes and earlier deliveries playable.

## Modified

## Removed

## Decisions

## Notes

Compare a theme across a crossfade with a separate credits tail. Move a scene, replace the take and restore an earlier program. Check negative offsets, partial listens, mixed-base ducking refusal and an intervening issue after preview.
