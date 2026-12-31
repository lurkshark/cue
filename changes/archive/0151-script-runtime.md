---
module: cue
phase: applied
run: 20261231T012221-2059326b0d19468b9d6a09ad
---

## Motivation

A production aimed for about 30 minutes and ended at 37. Its script forecast implied about 38 minutes of performance, but `estimate --script` gives the length of each job only, next to its price, so nobody added it up. The overrun became clear after the recordings were paid for. A director should see how long the script will run before ordering, and how the recorded scenes change that.

## Interface

`estimate --script` also returns `runtime`:

- `estimated_ms`, the length of all active scenes as written.
- `current_ms`, the same total with the real length of each recorded scene in place of its estimate.
- `recorded_scenes`, `estimated_scenes`, `draft_scenes` and `unknown_scenes`, which are counts.
- `gaps_ms`, the gaps set in the saved program edit.

Each entry in `scenes` has `estimated_ms`, and `recorded_ms` if it is recorded.

## Added

### CUE-364
A scene's `estimated_ms` MUST be the length that its performance job is priced by. It covers spoken words, pauses and effects, and doesn't change when the scene is recorded. `runtime.estimated_ms` is the sum over active scenes, including drafts. Retired scenes are left out.

### CUE-365
A scene's `recorded_ms` MUST be the length of its current committed audio: its mix if it has one, otherwise its edit, otherwise its selected take. A layered scene has none until a mix is committed. `runtime.current_ms` uses `recorded_ms` where there is one and `estimated_ms` for the other scenes.

### CUE-366
A scene whose length can't be estimated and isn't recorded MUST count in `unknown_scenes` and have no `estimated_ms`. This includes a layered scene that is priced by its text and a scene with missing direction. While there is one, `estimated_ms` or `current_ms` in `runtime` is left out if that scene is missing from it, so a partial sum isn't taken for the whole.

### CUE-367
`runtime` MUST count drafts in `draft_scenes`, and `cue help estimate` MUST say that the total covers the script written so far, not the rest of the story. It says that gaps are reported separately, that overlaps and program sounds aren't included, and that `cue check program` gives the exact length once every scene is recorded.

### CUE-368
Prices, holds, blocked scenes and their totals in `estimate --script` MUST stay the same. The command still works offline, needs no credentials, and doesn't decode audio for the runtime.

## Modified

## Removed

## Decisions

- script-runtime: Cue doesn't store a target length. The brief can state one in its own words, and the producer decides whether a longer program is acceptable.

## Notes

From the comment on issue #29. Comparing past estimates with real lengths and charges is left out.

The forecast in that production was 5,785,000 micros, which is 2,314 seconds at 2,500 micros per second. The selected performances ran 2,209.656 seconds, about 5% less, so the estimate is close enough for this use.

`forecastPerformance` in `project/script_forecast.go` computes the length for Seed jobs. Drama jobs are priced by text and have none. Takes and edits keep their frame counts in the catalog.

The focused fail-first command was `env -u OPENROUTER_API_KEY -u FAL_KEY CGO_ENABLED=0 go test ./packages/cue/evals -run '^Test_CUE_36[4-8]_' -count=1 -v`. All seven cases in `packages/cue/evals/script_runtime_test.go` reached their assertions and failed on missing runtime fields or missing estimate help. The fixtures verified the selected 24 kHz take, committed edit and mixes, competing previews, saved program gaps and overlap, and the decode failure from truncated retained audio. The existing CUE-128 and CUE-174 through CUE-176 evals passed with the same offline environment.

Runtime reporting can be implemented in the writable `packages/cue/internal/project/script_forecast.go`, using the catalog metadata in `recording.go`, `performance_edit.go`, and `placement_store.go` and the saved plan in `program_edit.go` in that directory. The command and help are in `packages/cue/internal/entry/script_forecast.go` and `packages/cue/internal/entry/help.go`.
## Audit

No findings; checked CUE-364, CUE-365, CUE-366, CUE-367, CUE-368
## Provenance

- evals 2026-12-31T01:30:25.652658755Z agent=manual fireweed=0.3.2 playbook=8166530e0229b7590dd653f9fa89410297de4d1dc86a99a4be123a7c6c8208a6 tests=1858 failing=18 passing=1840
- audit 2026-12-31T01:30:54.343818525Z agent=manual fireweed=0.3.2 playbook=d07165ee60a1dfc33c7fb7539847425d0d782bf03907a858ad0efd72bb5ac5e3 tests=0 failing=0 passing=0
- impl 2026-12-31T01:35:29.406608998Z agent=manual fireweed=0.3.2 playbook=207a5c2f00b27912675d61410b96197c1266336521f13d85cf071b47c901ffad tests=1858 failing=0 passing=1858

