---
bases:
    CUE-499: cba46cd1
module: cue
---

## Motivation

A cut can click or swallow a syllable even when the audio on both sides of it is unchanged. Cue already asks for another listen at a new cut in the edit, and the scene mix that contains the same cut is reported as fully heard.

## Interface

Coverage of a scene's mix and of the program treats a new join in the dialogue as the edit's coverage does (CUE-488). `cue next` and `project.status()` return the short range around the join. Everything else that was heard stays heard.

## Added

## Modified

### CUE-499
Listening coverage of a scene's mix MUST carry over to a later version exactly where the audio is unchanged, including where it moved. A changed level, sound or gap needs another listen only where it can be heard. A new join in the dialogue needs one too, even if the audio on both sides is unchanged. A report on a preview doesn't count for the applied scene.

## Removed

## Decisions

## Notes

The producer decided this after the review of `395386e`.

`mapSignals` in `packages/cue/internal/project/script_mix_coverage.go` builds the mix's map from the dialogue without its joins. Use the range that the edit's coverage already uses for a join, moved to the scene's clock. A join that an earlier heard report covered stays heard after it moves.

Report a scene's mix as heard, cut 200 ms from a quiet passage without a fade, and check that exactly the range around the cut is left for the scene and for the program. Removing the cut again leaves nothing to hear. Cover a track with its own edit (CUE-508).
