---
bases:
    CUE-432: 7a0dabb0
module: cue
---

## Motivation

A writer replaces a bell with a gunshot in the script. Cue gives the gunshot the bell's old ID, and with it the bell's recording. The scene reports that the gunshot is recorded, and the finished drama plays a bell.

## Interface

An ID that Cue chooses for a cue is always new to the scene. An ID that the writer puts in the text still refers to the earlier cue with that ID, so going back to an earlier script brings back its recordings.

## Added

## Modified

### CUE-432
`scene.set_script(text)` MUST replace the scene's cues. A cue whose ID stays keeps its identity, recordings and anchors when only its words change. A cue without an ID gets one that the scene has never used, not even for a cue that was removed since. `script.text` then shows it.

## Removed

## Decisions

- @spec(CUE-432) Cue IDs assigned by the screenplay parser use the next `cue-N` after every one the scene has used. That includes earlier versions of its script, its takes, marks and placements, and the explicit IDs in the replacement text.

## Removed decisions

- write-scenes: Cue IDs assigned by the screenplay parser use the next available `cue-N` in that scene. The parser reserves the IDs already in the scene and any explicit IDs in the replacement text.

## Notes

Reproduced at `395386e` in a layered scene. Set a script with `[effect bell 400ms]` and no ID, add a take for it and apply. Then set a script with `[effect gunshot 400ms]` in its place. Both get `cue-1`, and the scene reports the gunshot as recorded with the bell's take.

The IDs are assigned in `packages/cue/internal/project/screenplay.go`, which looks only at the scene's current cues. Cover `scene.set_script` and `project.set_script`, a cue removed several versions ago, a cue that was removed in the same run, and a restart between the steps. As a control, set an earlier script that names its IDs and check that its takes are selected again.
