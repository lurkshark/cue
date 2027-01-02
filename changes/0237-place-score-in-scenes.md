---
bases:
    CUE-501: faa443b9
module: cue
---

## Motivation

Two scenes need different entrances and fades on the same theme. The editor should be able to move one entrance without losing the shared recording.

## Interface

Allow `piece=project.piece(id)` on a music cue and `piece=ID` as a trailing token inside its screenplay header. Use `scene.place(scene.track(cue), ...)` to follow the piece. Keep unlinked music available as a local import. Set a placement's offset, source range, fades, gain and loop independently. A fixed audio value remains fixed.

## Added

### new:score-cue
A linked music cue MUST preserve piece ID, cue ID, description, start and local duration through staged reads, script replacement, export and reimport. Reject unknown pieces, wrong kinds or disabled score with the line or cue identified. Never alter the piece duration to fit the cue.

### new:linked-scene-score
Linked cues MUST share the piece selection without creating scene-owned copies or purchases. A linked track follows explicit take changes and plays into the music stem. A trim, fade, loop or level on one use leaves every other use untouched. Report missing, damaged or too-short sources with the placement ID instead of silently shortening.

### new:score-use-impact
Before selection, preview MUST list every affected scene and use, including invalid trims. Apply checks policy, stale reads and issues across all affected scenes. Preserve fixed placements, saved candidates, unchanged performance approvals and unaffected listening ranges. Retiring one scene leaves the other uses intact.

## Modified

### CUE-501
`scene.place` MUST accept `scene.track(cue)` for independent recorded sounds and linked music. Follow the selected recording and current edit even after a change. A fixed audio value never follows a selection. Either may play inside a gap. If the source is missing, the check names the cue and linked piece where applicable.

## Removed

## Decisions

## Notes

Place the same theme in two scenes and twice in one scene. Switch between a long and a short candidate. Compare the affected master frames, the untouched unscored frames at fixed length and the frozen audio. Try a stale selection after editing the other scene.
