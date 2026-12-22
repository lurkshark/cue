---
module: cue
phase: applied
run: 20261222T152603-5faab50aac007fbbd0d26c70
---

## Motivation

The page turn must survive moving a knock. A repeated syllable needs a clean join.

## Interface

audio.join(parts, crossfade_ms=...), Audio.insert(at,material,crossfade_ms=...), Audio.replace(start,end,material), Audio.remove(start,end), with frame variants.

Use the retained cue.Run or cue.RunWith boundary. See cue-design.md §§ 4, 6, 8, 11.

## Added

### CUE-084
Concatenate, trim, repeat and reorder immutable selections, with explicit gaps and per-join fades. Join MUST consume the overlap once with equal-power default. Return a source-to-result map including repeated spans, gaps and overlaps. Plain zero-overlap joins MUST preserve exact frames.

### CUE-085
An interior insertion MUST add material length minus twice its overlap and preserve samples outside both joins. Replacement and removal MUST close the intended range only. Reject excessive overlaps, negative durations and cuts outside the available source. Warn and suggest nearby quieter boundaries for abrupt nonquiet cuts.

## Modified

## Removed

## Decisions

- The frame variants are `audio.join_frames`, `Audio.insert_frames`, `Audio.replace_frames`, and `Audio.remove_frames`. `crossfade_ms` on `audio.join` and `crossfade_frames` on `audio.join_frames` accept either one duration for every join or a list with one duration per join in playback order. An omitted join overlap is zero, and an explicit gap is an `audio.silence` part.
- A composed audio report exposes `time_map.spans`. Each span gives half-open `result_start_frame` and `result_end_frame` on the result's 48 kHz clock and a `kind` of `source` or `gap`. Source spans also give `source_digest`, `source_start_frame`, and `source_end_frame` on their source-aligned working clock. Overlap contributors share the corresponding result frames.
- Audio reports expose each abrupt-cut advisory in `warnings` with `cut_frame` and `suggested_frame` relative to the immediate audio being cut. Suggestions leave the requested cut in place.
- Splices are available in `cue run`. An insertion at either endpoint uses a single overlap, and removing the full range returns a reportable zero-frame value.
- A one-frame overlap samples the midpoint of the equal-power curve. Abrupt cuts search within 10 ms for a lower local peak across both channels and report the original cut frame when no quieter boundary is found.

## Notes

- Implementation can add the Starlark bindings and API descriptions under `packages/cue/internal/hosted/`, using `audio.go` and `registry.go`. Exact PCM splicing, source mapping and quieter-boundary detection can live beside `packages/cue/internal/media/audio_value.go`. These paths are implementation-writable. The retained facade builds with the existing script diagnostics, so no stub is needed.
- `CGO_ENABLED=0 GOPROXY=off go test -count=1 ./packages/cue/evals -run '^Test_CUE_08[45]_'` compiled and reached the hosted runtime. CUE-084 failed with `SCRIPT_FAILED` for missing `audio.join` and `audio.join_frames`. CUE-085 failed with `SCRIPT_FAILED` for missing `Audio.insert`, `Audio.replace`, and `Audio.remove`.
- `CGO_ENABLED=0 GOPROXY=off fireweed verify cut-and-insert` passed the evals phase and accepted fail-first evidence for both IDs. It reported the existing B02 case-count warnings for CUE-005, CUE-013, CUE-018, and CUE-060. `CGO_ENABLED=0 GOPROXY=off go test -count=1 ./... -skip '^Test_CUE_08[45]_'` passed.
- `CGO_ENABLED=0 GOPROXY=off go test -count=1 ./packages/cue/evals -run '^Test_CUE_08[1-5]_'` and `CGO_ENABLED=0 GOPROXY=off go test -count=1 ./...` passed with the implementation. `CGO_ENABLED=0 GOPROXY=off fireweed verify cut-and-insert` passed the impl phase with the same four existing B02 case-count warnings.
- An offline CLI smoke check verified nested overlap maps after clipping and rejoining, single crossfades at both insertion endpoints, a zero-frame report after full removal, and `LIMIT_EXCEEDED` under a lowered splice scratch budget.
## Audit

No findings; checked CUE-084, CUE-085
## Provenance

- evals 2026-12-22T15:32:12.715642Z agent=manual fireweed=0.3.1 playbook=5e05bacdae954379b468564c11429c5532016e26a7afbcd418f9bdb9441e151c tests=588 failing=8 passing=576
- audit 2026-12-22T15:32:39.238974Z agent=codex fireweed=0.3.1 playbook=af82dfbbb21a41a13c693f48de95ff7540e3b1a20f18c8f6a1a65e0106b7dc96 tests=0 failing=0 passing=0
- impl 2026-12-22T15:39:10.107775Z agent=manual fireweed=0.3.1 playbook=5f856d6bcab308b9ff1a8a7c03b9d2547744112aba81dd30dea8f61ec8062b03 tests=588 failing=0 passing=584

