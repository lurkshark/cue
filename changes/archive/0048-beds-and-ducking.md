---
module: cue
phase: applied
run: 20261222T200147-d5862dd1fa2eb08b72d9a08f
---

## Motivation

A long room tone should continue behind speech without obscuring words or clicking at a loop boundary.

## Interface

Layered draft extensions until, crossfade_ms, duck_db, tail_ms. Inspect active speech and resolved layer spans in mix-check.

Use the retained cue.Run or cue.RunWith boundary. See cue-design.md §§ 6–9.

## Added

### CUE-121
Cue MUST repeat ambience to an explicit end anchor, using equal-power overlap and trimming the final repetition to the requested frame. Require enough source for both edges, at least three fade lengths. Reject an empty loop, an end before start and unsupported negative fade.

### CUE-122
A negative duck_db MUST lower only the configured layer during speech, with 20 ms detection windows, merged short breaks below 500 ms, an anticipatory ramp up to 120 ms and recovery over 400 ms. Expose active spans. Preserve levels when disabled and avoid treating an empty tail as speech.

## Modified

## Removed

## Decisions

- A layer's `until` object uses the existing anchor selectors `anchor`, `gap`, or `after` to give an exclusive chapter end frame. Omitted or zero `crossfade_ms` joins repetitions without overlap.
- Detect activity in the compiled dry dialogue on chapter-aligned windows. Report merged intervals as `active_speech_spans` with half-open `start_frame` and `end_frame`, alongside the confirmed cue times in `speech_spans`.
- Use the full 120 ms anticipation when the chapter contains that much audio before the detected onset. An omitted or zero `duck_db` preserves the layer's configured level.
- A positive `crossfade_ms` requires a standalone `until` loop. Normalize from the trimmed source and apply treatment across the looped direct span, with reflections retaining their ordinary decay after the endpoint.
- A window is active at −50 dBFS RMS or above in either dry dialogue channel after boundary fades. Ducking ramps linearly in amplitude over the treated layer, using the stronger attenuation when ramps meet, and positive `duck_db` is invalid.

## Notes

- `CGO_ENABLED=0 GOPROXY=off go test ./packages/cue/evals -run '^Test_CUE_(121|122)_' -count=1 -v` compiled and ran through `cue.RunWith` using synthetic stereo PCM and a transport that rejects HTTP. CUE-121 failed on valid finish and gap loops because the current draft parser rejects `until`. CUE-122's control mix with ducking omitted matched the expected WAV samples, and the zero and negative settings failed because the parser rejects `duck_db`. The invalid-loop cases already return the expected code and subject at the parser.
- `CGO_ENABLED=0 GOPROXY=off fireweed verify beds-and-ducking` passed the evals phase. It reported existing B02 case-count warnings for CUE-005, CUE-013, CUE-018, CUE-060, and CUE-117. `git diff --check` passed.
- Implementation can extend the writable draft parser in `packages/cue/internal/project/mix_draft.go`, anchor resolution and reporting in `packages/cue/internal/project/layered_mix.go`, and DSP in `packages/cue/internal/media/dialogue_mix.go`, `audio_splice.go`, and `treatment.go`. The retained facade already builds.
- `CGO_ENABLED=0 GOPROXY=off go test ./packages/cue/evals -run '^Test_CUE_(118|119|120|121|122)_' -count=1 -v` passed the public layered-mix evals. An additional temporary public-boundary check passed for a confirmed `after` endpoint, trimmed repetition maps, ducked reflections, tail silence, and rejection of competing end selectors.
- `CGO_ENABLED=0 GOPROXY=off fireweed verify beds-and-ducking` passed implementation verification with the same five existing B02 case-count warnings. `git diff --check` passed.
## Audit

No findings; checked CUE-121, CUE-122
## Provenance

- evals 2026-12-22T20:07:33.728972Z agent=manual fireweed=0.3.1 playbook=5e05bacdae954379b468564c11429c5532016e26a7afbcd418f9bdb9441e151c tests=833 failing=6 passing=827
- audit 2026-12-22T20:08:30.008284Z agent=codex fireweed=0.3.1 playbook=af82dfbbb21a41a13c693f48de95ff7540e3b1a20f18c8f6a1a65e0106b7dc96 tests=0 failing=0 passing=0
- impl 2026-12-22T20:14:07.449847Z agent=manual fireweed=0.3.1 playbook=5f856d6bcab308b9ff1a8a7c03b9d2547744112aba81dd30dea8f61ec8062b03 tests=833 failing=0 passing=833

