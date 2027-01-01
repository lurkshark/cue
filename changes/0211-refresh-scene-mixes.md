---
module: cue
fixes:
  - CUE-489
  - CUE-490
  - CUE-501
---

## Motivation

A director selects a better take and listens to the scene. Cue plays the old take and reports that the audio is current. An approval given at that point is for the wrong recording.

## Interface

`cue listen`, `cue check`, `cue render`, `scene.mix` and the program always use the scene's current takes, edits, placements and strategy. This holds after an applied change and after a recording arrives from a provider, whether or not the scene has placements now or had some before.

A scene that needs no new audio keeps its stored mix, and its listening coverage carries over as before.

## Added

## Modified

## Removed

## Decisions

- @spec(CUE-489,CUE-490,CUE-501) Whatever reads a scene's audio compares the stored mix with the takes, edits, placements and strategy it was made from, and rebuilds it when they differ. Being stored is never taken as proof that a mix is current.

## Notes

Three ways to get a mix that is out of date at `395386e`:

1. Place a sound, apply, remove every placement, apply, and then select another take or change the edit. `cue listen scene:ID` plays the old take, and `cue render scene:ID` returns it with `"stale": false`. `mixUpdates` in `packages/cue/internal/project/script_mix_store.go` skips the scene when both settings are empty, even if a mix is stored.
2. Place `scene.track(cue)` before its recording exists, then let `cue submit` deliver the first take for that cue. The delivery in `provider_delivery.go` selects the take and leaves the mix as it was. `confirm_timing()` then does nothing, so the placement can't be resolved.
3. Change the strategy of a project with recorded scenes. `mixUpdateIDs` doesn't consider it.

Compare the audio digest with a mix made from scratch, in the process that made the change and in a new one. Use the offline provider fixture for the second case. As a control, edit a different scene and check that this scene's mix and coverage stay as they are, without decoding anything.
