---
module: cue
phase: applied
run: 20261222T194427-d505261c6d8ab4d442ee166b
---

## Motivation

The Wonderful Window placed separate effects into measured gaps while preserving the dialogue.

## Interface

cue mix-check SCENE DRAFT; cue render SCENE DRAFT. For layered scenes accept a versioned edit with dialogue_sha256, named gaps, layers keyed by sound cue and tail_ms.

For an insert, supply an ordered effects list and optional nonnegative hold_ms. Start with 100 ms of dialogue, a sample at 80 ms and a quiet cut at 50 ms. Add 10 ms of lead-in, a 4 ms offset, a 30 ms ring and a 5 ms hold. Expect the ring at 64–94 ms, the sample at 129 ms and duration 149 ms. Repeat with two effects, changed trims, no hold and a delayed reflection.

Use the retained cue.Run or cue.RunWith boundary. See cue-design.md §§ 6–9.

## Added

### CUE-118
Cue MUST construct a stereo dialogue timeline from the selected performance. Support ordered named gaps at valid original offsets with boundary fades and optional leading silence. Preserve explicit fixed pauses. Rebase later positions exactly once. Return the named gaps, source map, speech spans and chapter-local clock.

### CUE-119
Cue MUST resolve isolated selected effects, ambience and imported music by cue and digest. Place each relative to start, a named gap, speech end or finish plus signed offset. Apply trim, requested peak normalization, fades, gain, pan and treatment once. Reject missing or stale layers, conflicting anchors, unsafe cuts and out-of-bounds starts with the responsible ID.

### CUE-120
An effect insert MUST advance the next line by each ordered offset and trimmed direct duration plus the final hold, which defaults to zero. Recalculate from source frames after every trim. Place subsequent effects relative to the preceding direct end. Reflections may overlap later speech and extend the render without delaying dialogue. Reject invalid or repeated effect IDs, negative insert offsets and nonquiet cuts.

## Modified

## Removed

## Decisions

- A layered draft uses `version: 1`, optional `lead_in_ms`, an ordered `gaps` array, and a `layers` object keyed by bare sound cue ID. Each gap uses `name` and original-clock `at_ms`, with optional `duration_ms` for a fixed pause and `fade_ms` for linear fades at the two dialogue boundaries.
- Each layer's `audio_sha256` binds the selected recording for its cue. A standalone layer selects exactly one of `anchor: "start"` for chapter frame zero, `anchor: "finish"` for dry dialogue end, `gap: NAME` for the named gap's start, or `after: CUE` for the confirmed line's rebased end. The resolved start must lie from chapter zero through dry dialogue end, inclusive, and the layer may extend beyond that boundary.
- An insert gap lists its layer IDs in `effects`. An inserted layer's `offset_ms` is relative to the gap start or the preceding layer's direct end, and `hold_ms` follows the last direct end. Only cues named by the draft participate in the mix.
- `normalize_peak` is a linear full-scale target for the trimmed direct signal before the existing fade, gain, pan, and room treatment settings. `trim_start_ms` and `trim_end_ms` reuse the existing placement trim convention.
- The mix-check report and render manifest use `clock: "chapter"`, the existing `time_map.spans` convention, ordered `gaps` with `name`, `source_frame`, `start_frame`, and `end_frame`, and `speech_spans` with `cue`, `start_frame`, and `end_frame` from confirmed performance marks. Resolved `layers` are keyed by cue and report `source_digest`, the trimmed working-frame bounds `source_start_frame` and `source_end_frame`, and chapter-local `start_frame`, `direct_end_frame`, and `end_frame`.
- Invalid draft settings use `INVALID_MIX_DRAFT` with the affected gap or cue as subject when available. Reuse `RECORDING_CHECK_FAILED` for an absent selected recording and `STALE_AUDIO_SOURCE` for an altered recording or digest mismatch, naming the cue for a layer and the take for the dialogue.
- Gap cuts are strictly increasing on the selected performance's working clock. An insert or an unfaded interior fixed gap uses the existing stereo cut threshold, and a cut through a confirmed speech span is invalid even with a fade.
- A gap on a confirmed line's start shifts that line, and a gap on its end follows the line. Tail silence follows the later of dry dialogue end and the final treated layer frame.
- An omitted gap or layer collection is empty. Normalize a nonsilent trimmed signal to a target above zero and at most one.

## Notes

- `CGO_ENABLED=0 GOPROXY=off go test ./packages/cue/evals -run '^Test_CUE_(118|119|120)_' -count=1` compiled and ran through `cue.RunWith` with synthetic PCM and a transport that rejects HTTP requests. All six new top-level evals reached the layered draft commands and failed because the current mix route returns `INVALID_RECORDING_JOB` for layered scenes.
- `CGO_ENABLED=0 GOPROXY=off fireweed verify layered-dialogue` passed the evals phase and accepted the fail-first results. Fireweed reported existing B02 case-count warnings for CUE-005, CUE-013, CUE-018, CUE-060, and CUE-117. `git diff --check` passed.
- Implementation can extend the writable command and help files `packages/cue/internal/entry/mix.go` and `help.go`, draft parsing and mix preparation in `packages/cue/internal/project/mix_draft.go` and `mix.go`, and the writable PCM editing and treatment files in `packages/cue/internal/media/`. The retained facade already builds.
- Implementation passed all six CUE-118 through CUE-120 evals with `CGO_ENABLED=0 GOPROXY=off go test ./packages/cue/evals -run '^Test_CUE_(118|119|120)_' -count=1`. The fixtures exercised mix-check, preview render, and WAV export through `cue.RunWith` with offline PCM.
- `CGO_ENABLED=0 GOPROXY=off fireweed verify layered-dialogue` passed the implementation phase. It reported the existing B02 case-count warnings for CUE-005, CUE-013, CUE-018, CUE-060, and CUE-117. `git diff --check` passed.

## Audit

No findings; checked CUE-118, CUE-119, CUE-120
## Provenance

- evals 2026-12-22T19:52:42.96129Z agent=manual fireweed=0.3.1 playbook=5e05bacdae954379b468564c11429c5532016e26a7afbcd418f9bdb9441e151c tests=821 failing=24 passing=797
- audit 2026-12-22T19:53:41.642751Z agent=codex fireweed=0.3.1 playbook=af82dfbbb21a41a13c693f48de95ff7540e3b1a20f18c8f6a1a65e0106b7dc96 tests=0 failing=0 passing=0
- impl 2026-12-22T20:01:46.457286Z agent=manual fireweed=0.3.1 playbook=5f856d6bcab308b9ff1a8a7c03b9d2547744112aba81dd30dea8f61ec8062b03 tests=821 failing=0 passing=821

