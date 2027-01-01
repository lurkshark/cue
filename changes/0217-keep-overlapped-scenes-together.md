---
module: cue
fixes:
  - CUE-533
---

## Motivation

An author adds a short scene between two scenes that overlap. The change applies, and from then on every gap, overlap and delivery setting fails with the same message, including the command that is meant to remove the overlap.

## Interface

Two scenes that overlap stay neighbors until the overlap is cleared. `add_scene(after=)`, `restore`, `set_order` and a script text that would separate them fail with `INVALID_PROGRAM`. The message names both scenes and gives the `clear_join` call to run first. Clearing the overlap and adding the scene can be one change.

`program.clear_join(a, b)` also works for two scenes that are no longer neighbors, or of which one is retired.

## Added

### new:protect-overlapped-scenes
Adding, restoring or moving a scene between two scenes that overlap MUST fail, name both and change nothing. `cue apply` checks this again, so that an overlap applied after the run also stops the change.

### new:clear-any-overlap
`program.clear_join` MUST remove the gap or overlap stored for two scenes, whether or not they are neighbors or active now. If nothing is stored for them, it stages nothing.

## Modified

## Removed

## Decisions

- @spec(new:protect-overlapped-scenes) An overlap is never dropped as a side effect of moving scenes, because its length was chosen by ear.

## Notes

Reproduced at `395386e`. Overlap recorded scenes 01 and 02, apply, and run `project.add_scene("04", ..., after="01")`. After that is applied, `set_gap`, `set_delivery` and `clear_join("01", "02")` all fail with "choose two adjacent scenes in program order after 01". `set_order` already refuses the same arrangement.

`validateProgramJoins` in `packages/cue/internal/project/script_program.go` runs on every program edit but not when a scene is added or restored, and `SetProgramJoin` asks for neighbors even to clear.

For `restore`, retire scene 02, overlap 01 with 03, and restore 02. Retiring one of two overlapped scenes stays possible, and restoring it brings the overlap back if they are neighbors again.
