---
module: cue
phase: applied
run: 20261222T121955-cc9a24d2eab2c146401ff11e
---

## Motivation

The wine pour in The Double Shadow matched the nominal time but missed the spoken offer by about 23 seconds.

## Interface

cue review SCENE --timing [SOUND_ID LINE_ID] [--sound-ms N] [--line-ms N].

Use the retained cue.Run or cue.RunWith boundary. See cue-design.md §§ 5, 7.

## Added

### CUE-052
Cue MUST list sound IDs, planned starts and surrounding dialogue IDs. For a selected pair return planned and measured or estimated positions on the raw clock and signed line_minus_sound_ms. Positive means sound first. Mark unavailable data explicitly.

### CUE-053
Manual offsets MUST override the respective estimate independently. Return a batch-playable plan covering both events even when far apart, with labels and line text. Reject wrong cue kinds and out-of-range times. Preserve all editorial state.

## Modified

## Removed

## Decisions

- The `sounds` array lists `sfx`, `ambience`, and `music` cues in document order. Each entry gives `cue`, `planned_start_ms`, and the nearest dialogue cue IDs in `before` and `after`, with null for absent values.

- A pair receipt identifies the `scene` and selected raw performance by `ref`, `digest`, and `stage`. The `sound` and `line` objects give `cue`, `planned_start_ms`, raw `start_ms`, and `timing` (`estimated`, `explicit`, or `unavailable`), and `line.text` gives the canonical dialogue. Unavailable positions and differences are null.

- Estimate the sound onset from an audio attack candidate near its authored start. Estimate the line from the current transcript alignment of the selected raw performance. Missing evidence leaves that position unavailable.

- Return a `plan` array in the existing batch format, using the selected take ref and labels that identify the covered cues. Use focused excerpts for distant events and allow a shared excerpt when both events fall together.

- Wrong or unknown cue kinds return `INVALID_TIMING_CUE`. Invalid manual offsets return `INVALID_TIMING_RANGE`. Both identify the offending cue in `error.subject`. Manual points use whole milliseconds and must identify a frame before EOF.

- Select the nearest attack candidate within 1,000 ms of the planned sound start, preferring the earlier candidate on a tie.

- Playback excerpts include up to 500 ms before and 2,500 ms after each available position, clipped to the recording. Return the excerpts in source order and merge windows that touch or overlap.

- A pair with one available position offers playback for that position. If the selected recording fails validation, return the existing stale audio diagnostic with its take reference.

## Notes

- The focused Go run compiled and exercised the public facade. CUE-052 failed when the current review dispatcher returned `USAGE` for the sound inventory and valid pairs. CUE-053 failed when valid manual points returned `USAGE`, invalid cue and time arguments lacked their specific diagnostics, and review help omitted `--timing`.

- The existing Go suite passed with CUE-052 and CUE-053 excluded. `fireweed verify timing-check` passed in evals, with existing case-count warnings for CUE-005, CUE-013, and CUE-018. Verification used `CGO_ENABLED=0`, `GOPROXY=off`, and a temporary Go build cache.

- The public facade compiles without a temporary stub. Dispatch and help belong in the implementation-writable `packages/cue/internal/entry/review.go` and `help.go`. A disposable timing handler in `packages/cue/internal/entry/` can emit the existing batch plan format. A disposable file in `packages/cue/internal/project/` can read the scene, raw selection, and current transcript from one catalog snapshot and use the signal analysis in `packages/cue/internal/media/` for onset candidates.

- The implementation passed the focused CUE-052 and CUE-053 public facade evals with `CGO_ENABLED=0` and `GOPROXY=off`, including exact stereo batch playback, independent overrides, and preservation of editorial state.

- `go test ./... -count=1` and `fireweed verify timing-check` passed offline in implementation. Fireweed reported the existing case-count warnings for CUE-005, CUE-013, and CUE-018.

## Audit

No findings; checked CUE-052, CUE-053
## Provenance

- evals 2026-12-22T12:25:35.472512Z agent=codex fireweed=0.3.1 playbook=5e05bacdae954379b468564c11429c5532016e26a7afbcd418f9bdb9441e151c tests=333 failing=21 passing=309
- audit 2026-12-22T12:25:59.457395Z agent=codex fireweed=0.3.1 playbook=af82dfbbb21a41a13c693f48de95ff7540e3b1a20f18c8f6a1a65e0106b7dc96 tests=0 failing=0 passing=0
- impl 2026-12-22T12:30:21.810765Z agent=codex fireweed=0.3.1 playbook=5f856d6bcab308b9ff1a8a7c03b9d2547744112aba81dd30dea8f61ec8062b03 tests=333 failing=0 passing=330

