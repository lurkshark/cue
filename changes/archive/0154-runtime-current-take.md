---
bases:
    CUE-365: 48660b46
module: cue
phase: applied
run: 20261231T032919-d4901a736fe62a762902a553
---

## Motivation

A producer uses `estimate --script` to see how long the program will run before paying for more recordings. For a scene with placed sounds, it can report the length of an old mix. If a longer retake is selected, the scene keeps the length of the mix made with the earlier take. If a sound is placed before the scene is recorded, the scene counts as recorded and has the length of that sound. Both make the program look shorter than it is, so an overrun stays hidden until the recordings are paid for.

## Interface

`recorded_ms` and `runtime.current_ms` in `estimate --script` agree with the lengths that `check program` reports. No field changes.

## Added

### CUE-378
An integrated scene with no selected take MUST have no `recorded_ms`, even if sounds are placed in it. It isn't counted in `recorded_scenes`, and `runtime.current_ms` uses its `estimated_ms`.

### CUE-379
When another take is selected for an integrated scene, `recorded_ms` MUST follow that take. The length of a mix made with the earlier take doesn't count. A sound that is anchored to the earlier take isn't counted until it is placed again, and `estimate --script` still succeeds.

## Modified

### CUE-365
A scene's `recorded_ms` MUST be the length that the scene has in the program. For an integrated scene, that is the length of its edit if it has one, otherwise of its selected take, and it is longer if a placed sound plays past that end. A layered scene has none until a layered mix is committed, and then it is the length of that mix. `runtime.current_ms` uses `recorded_ms` where there is one and `estimated_ms` for the other scenes.

## Removed

## Decisions

- @spec(CUE-365) The length comes from the current take, edit and placements, as in the program, because a saved mix isn't rebuilt when another take is selected.

## Notes

Found in the review of pull request #66, which implements the changes up to 0153. This change needs `script-runtime` from that queue.

`recordedSceneMS` in `project/script_forecast.go` returns the frames of the latest row in `scene_placement_mixes` before it looks at the selected take. `programSceneAudio` in `project/program.go` instead takes the frames of the edit or take and extends them to the end of each resolved placement. A prototype did the same with `placementSettings` and `ResolvedPlacements`, which read only the catalog, so CUE-368 still holds. A scene with a saved edit isn't affected, because Cue refuses to select another take for it.

| Integrated scene | `check program` | Before | Prototype |
|---|---|---|---|
| 320 ms sound, no take | no recording | 320 | none |
| Then a 2,000 ms take is imported | 2,000 | 320 | 2,000 |
| 2,700 ms mix, then a 4,000 ms take is selected | 4,000 | 2,700 | 4,000 |
| 2,000 ms take, and a sound that ends at 2,700 ms | 2,700 | 2,700 | 2,700 |
| Sound anchored to a line in the earlier take, then a 4,000 ms take is selected | `UNRESOLVED_PLACEMENT_ANCHOR` | 2,800 | 4,000 |
## Provenance

- evals 2026-12-31T03:38:35.581603494Z agent=manual fireweed=0.3.2 playbook=8166530e0229b7590dd653f9fa89410297de4d1dc86a99a4be123a7c6c8208a6 tests=1883 failing=3 passing=1880
- audit 2026-12-31T03:38:44.983240568Z agent=manual fireweed=0.3.2 playbook=d07165ee60a1dfc33c7fb7539847425d0d782bf03907a858ad0efd72bb5ac5e3 tests=0 failing=0 passing=0
- impl 2026-12-31T03:43:35.732131755Z agent=manual fireweed=0.3.2 playbook=207a5c2f00b27912675d61410b96197c1266336521f13d85cf071b47c901ffad tests=1883 failing=0 passing=1883

## Audit

No findings; checked CUE-365, CUE-378, CUE-379
