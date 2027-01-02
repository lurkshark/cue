---
bases:
    CUE-501: faa443b9
module: cue
---

## Motivation

Two scenes need different entrances and fades on the same theme. The editor should be able to move one entrance without losing the shared recording.

## Interface

Allow `piece=project.piece(id)` on a music cue and `piece=ID` as a trailing token inside its screenplay header. Use `scene.place(scene.track(cue), ...)` to follow the piece. Expose the shared source edit as `piece.edit` and through the linked track's edit operations. A take change leaves an edit of the old take unused under CUE-489. Keep unlinked music available as a local import. Set a placement's offset, source range, fades, gain and loop independently. A fixed audio value remains fixed.

## Added

### new:score-cue
A linked music cue MUST preserve piece ID, cue ID, description, start and local duration through staged reads, script replacement, export and reimport. Reject unknown pieces, wrong kinds or disabled score with the line or cue identified. Never alter the piece duration to fit the cue.

### new:linked-scene-score
Linked cues MUST share the piece selection without creating scene-owned copies or purchases. A linked track follows explicit take changes and plays into the music stem. A trim, fade, loop or level on one use leaves every other use untouched. Report missing, damaged or too-short sources with the placement ID instead of silently shortening.

### new:score-use-impact
Before applying a selection or shared edit, preview MUST list every affected scene and use, including invalid trims. Apply checks policy, stale reads and issues across all affected scenes. Preserve fixed placements, saved candidates, unchanged performance approvals and unaffected listening ranges. Retiring one scene leaves the other uses intact.

### new:score-track-ownership
A linked music track MUST expose the piece selection and its current edit. Only the piece owns selection and source edits. Reject scene-local take additions and selections for that track with guidance to use the piece. Give placements IDs distinct from cue and piece identities. Revalidate every linked use after a shared edit or selection, while preserving the captured source of historical uses.

## Modified

### CUE-501
`scene.place` MUST accept `scene.track(cue)` for independent recorded sounds and linked music. Follow the selected recording and current edit even after a change. A fixed audio value never follows a selection. Either may play inside a gap. If the source is missing, the check names the cue and linked piece where applicable.

## Removed

## Decisions

## Notes

Place the same theme in two scenes and twice in one scene. Remove just one cue's placement and verify that the other entrance does not satisfy it. Switch between a long and a short candidate. Compare the affected master frames, the untouched unscored frames at fixed length and the frozen audio. Try a stale selection after editing the other scene.
