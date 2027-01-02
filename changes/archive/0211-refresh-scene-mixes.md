---
fixes:
    - CUE-489
    - CUE-490
    - CUE-501
module: cue
phase: applied
run: 20270102T013059-4d4e828c41cb4bced081e76a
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
- Whole project sounds and envelopes carry across an integrated or layered strategy change. Layered-only gaps and placements stay in the scene and are reported as unresolved under the integrated strategy.

## Notes

Three ways to get a mix that is out of date at `395386e`:

1. Place a sound, apply, remove every placement, apply, and then select another take or change the edit. `cue listen scene:ID` plays the old take, and `cue render scene:ID` returns it with `"stale": false`. `mixUpdates` in `packages/cue/internal/project/script_mix_store.go` skips the scene when both settings are empty, even if a mix is stored.
2. Place `scene.track(cue)` before its recording exists, then let `cue submit` deliver the first take for that cue. The delivery in `provider_delivery.go` selects the take and leaves the mix as it was. `confirm_timing()` then does nothing, so the placement can't be resolved.
3. Change the strategy of a project with recorded scenes. `mixUpdateIDs` doesn't consider it.

Compare the audio digest with a mix made from scratch, in the process that made the change and in a new one. Use the offline provider fixture for the second case. As a control, edit a different scene and check that this scene's mix and coverage stay as they are, without decoding anything.

Before implementation, the focused offline eval run used `CGO_ENABLED=0` with both provider keys unset. CUE-489 and CUE-490 returned the old scene digest from `listen` and `render` in both processes, and `render` reported `stale: false`. After the strategy switch, the CUE-490 scene still rendered layered stems under the integrated strategy. In CUE-501 the offline order recorded and selected the bell take, but `check` and `render` still returned `MIX_TIMING` and `listen` played the mix without the bell. The unrelated-scene control passed with zero decoded source frames and the same mix and listening coverage.

Implementation can use the existing internal mix record and read paths in `script_mix_store.go`, selection persistence in `provider_delivery.go`, and the delivery and playback consumers under `packages/cue/internal/project`.

The scene reads now resolve the same mix recipe from the current catalog snapshot. First recording selection refreshes any affected retained mix in the same catalog transaction. A mix refresh reads recipe metadata without decoding audio. An unchanged recipe keeps its retained ID and listening ranges.

`fireweed verify --quick` and the focused CUE-489, CUE-490, CUE-499, and CUE-501 evals passed offline. Additional local checks covered a named sound across both layout changes, listening coverage for a rebuilt recipe, and removing a layered gap after switching to the integrated layout.

## Provenance

- evals 2027-01-02T01:37:13.161563184Z agent=codex-gpt-6-2-sol-high delivery=host fireweed=0.3.2 playbook=8166530e0229b7590dd653f9fa89410297de4d1dc86a99a4be123a7c6c8208a6 tests=1245 failing=10 passing=1235
- audit 2027-01-02T01:38:00.261234253Z agent=codex-gpt-6-3-astra-high delivery=host fireweed=0.3.2 playbook=d07165ee60a1dfc33c7fb7539847425d0d782bf03907a858ad0efd72bb5ac5e3 tests=0 failing=0 passing=0
- impl 2027-01-02T01:49:27.904398241Z agent=codex-gpt-6-2-sol-high delivery=host fireweed=0.3.2 playbook=207a5c2f00b27912675d61410b96197c1266336521f13d85cf071b47c901ffad tests=1245 failing=0 passing=1245

## Audit

No findings; checked CUE-489, CUE-490, CUE-501
