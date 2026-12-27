---
module: cue
---

## Motivation

A director must be able to finish a scene of several minutes. Today a 60-second layered scene fails `cue render SCENE DRAFT --stems` and can't be committed with `set_layers`. At 120 seconds `cue mix-check` fails too. In a two-minute integrated scene, two one-second effects work two seconds apart and fail at opposite ends. The error says the scene exceeds the scratch memory limit, and the only way around it is to split the scene.

The limit adds up every buffer a mix has ever used, including buffers it has already released.

## Interface

The commands, drafts and results stay the same. The error for a mix that exceeds the limit stays for scenes that are still too large.

## Added

### new:five-minute-layers
For a five-minute layered scene with dialogue, looped and ducked ambience and an effect near each end, `mix-check`, `render`, `render --stems`, `master` and `render program` MUST succeed.

### new:commit-long-layers
A script MUST be able to commit a three-minute layered scene with `set_layers` under the default script limits. The committed mix MUST equal the `master` stem rendered from the same draft.

### new:distant-placements
In a three-minute integrated scene, two short placed sounds at opposite ends MUST mix in commands and scripts just as they do side by side. The distance between sounds doesn't decide whether a mix succeeds.

### new:mix-memory
Mixing a scene MUST count only the audio it holds at one time toward the 128 MiB scratch limit. A scene that still needs more returns the existing limit error and leaves no output.

## Modified

## Removed

## Decisions

## Notes

CUE-119 to CUE-124 still apply, so the output bytes for shorter scenes must not change.

With the limit raised and the code otherwise unchanged, a five-minute layered scene with 24 kHz mono dialogue used this much on a 4-core machine:

| Command | Time | Peak memory |
| --- | --- | --- |
| `mix-check` | 1.8 s | 420 MB |
| `render --stems` | 4.3 s | 641 MB |
| `set_layers` | 3.5 s | 698 MB |

Raising the limit alone isn't enough. Mix in fixed-size blocks and write stems to temporary files as they are produced. `mixPlacements` keeps a 16-byte sum for every frame between the first and last placement, which is why distance matters.

`set_layers` runs inside the 5-second script limit. That is why the script promise is three minutes and the command promise is five.

Generate the long recordings in the evals from a short repeating signal, and share one project between the cases.
