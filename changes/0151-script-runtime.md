---
module: cue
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

### new:runtime-estimate
A scene's `estimated_ms` MUST be the length that its performance job is priced by. It covers spoken words, pauses and effects, and doesn't change when the scene is recorded. `runtime.estimated_ms` is the sum over active scenes, including drafts. Retired scenes are left out.

### new:runtime-recorded
A scene's `recorded_ms` MUST be the length of its current committed audio: its mix if it has one, otherwise its edit, otherwise its selected take. A layered scene has none until a mix is committed. `runtime.current_ms` uses `recorded_ms` where there is one and `estimated_ms` for the other scenes.

### new:runtime-unknown
A scene whose length can't be estimated and isn't recorded MUST count in `unknown_scenes` and have no `estimated_ms`. This includes a layered scene that is priced by its text and a scene with missing direction. While there is one, `estimated_ms` or `current_ms` in `runtime` is left out if that scene is missing from it, so a partial sum isn't taken for the whole.

### new:runtime-scope
`runtime` MUST count drafts in `draft_scenes`, and `cue help estimate` MUST say that the total covers the script written so far, not the rest of the story. It says that gaps are reported separately, that overlaps and program sounds aren't included, and that `cue check program` gives the exact length once every scene is recorded.

### new:runtime-keeps-forecast
Prices, holds, blocked scenes and their totals in `estimate --script` MUST stay the same. The command still works offline, needs no credentials, and doesn't decode audio for the runtime.

## Modified

## Removed

## Decisions

- script-runtime: Cue doesn't store a target length. The brief can state one in its own words, and the producer decides whether a longer program is acceptable.

## Notes

From the comment on issue #29. Comparing past estimates with real lengths and charges is left out.

The forecast in that production was 5,785,000 micros, which is 2,314 seconds at 2,500 micros per second. The selected performances ran 2,209.656 seconds, about 5% less, so the estimate is close enough for this use.

`forecastPerformance` in `project/script_forecast.go` computes the length for Seed jobs. Drama jobs are priced by text and have none. Takes and edits keep their frame counts in the catalog.
