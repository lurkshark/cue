---
module: cue
phase: applied
run: 20261222T151033-90cf11466c012669235bad73
---

## Motivation

Separating a knock from speech requires precise, repeatable, non-destructive source cuts.

## Interface

Hosted take.audio, audio.clip(start,end), clip_frames(start,end), audio.silence(ms), audio.gain(db), audio.fade(in_ms,out_ms), listen(audio,label=...). cue listen HANDLE.

Use the retained cue.Run or cue.RunWith boundary. See cue-design.md §§ 4, 6, 8, 11.

## Added

### CUE-081
Audio values MUST retain digest, source rate, channels, exact frame counts, stage and time map. Resolve source selections once onto 48 kHz stereo with channel preservation, mono duplication and duration-correct resampling. Nested frame clips MUST equal direct selection. Reject contradictory units, empty and invalid spans.

### CUE-082
Silence MUST have exact length. Gain and fades MUST affect only the returned value. Zero gain adjustment preserves samples. Disallow nonfinite parameters and overlapping fades longer than the material. Reusing an input in two alternatives MUST leave both independent.

### CUE-083
listen MUST return only requested labeled audio handles with range, stage, duration, identity and expiry. A new process MUST be able to hear the exact preview via the ordinary bridge. Reject wrong-project or expired handles and offer regeneration without granting a decision.

## Modified

## Removed

## Decisions

- `report(audio_value)` exposes `digest`, `stage`, `source_sample_rate`, `source_channels`, and `source_frames` alongside the working `sample_rate`, `channels`, and `frames`. For a source selection, `time_map.start_frame` and `time_map.end_frame` locate the clip in the take's source-aligned 48 kHz clock.
- A clip's arguments are relative to its immediate input. A source extent that falls between working frames rounds up, consistent with existing stereo playback.
- A hosted run exposes requested auditions under `audio` in call order. Each entry uses the bridge's `handle`, `label`, `digest`, `stage`, `duration_ms`, and `expires_at` fields, with `start_frame` and `end_frame` in the source-aligned working clock for excerpts of a take. Unprocessed take excerpts keep the `raw` stage.
- Hosted audition handles replay through `cue listen HANDLE --out FILE` as 48 kHz stereo WAVs. Use `INVALID_AUDIO_HANDLE` for retrieval in a different project and `AUDIO_HANDLE_EXPIRED` once the expiry timestamp is reached, with the handle as the diagnostic subject and guidance to reopen the correct project or rerun the script.
- Synthetic silence uses the digest of its full 48 kHz stereo WAV and measures excerpt ranges from the start of that generated audio. Nonzero gain and fades use the `preview` stage and retain the input digest and time map. Fades are linear and gain saturates at the PCM16 limits.
- Auditions use the existing one-hour cache lifetime and scope retrieval to the physical project root and marker identity. Hosted audio uses cumulative decoded frame, scratch byte, and audition frame limits that can be lowered through `CUE_HOST_LIMITS`.

## Notes

- The public facade already builds. The implementation can add hosted bindings and capture in `packages/cue/internal/hosted/registry.go`, `execute.go`, and `encode.go`, and audio value operations alongside `packages/cue/internal/media/listen.go`. Take resolution and original validation can reuse `packages/cue/internal/project/recording.go`, `recording_check.go`, and `media_store.go`. Run receipts and scoped preview playback can extend `packages/cue/internal/entry/hosted.go`, `hosted_results.go`, `listen.go`, and `playback_handles.go`. These paths are implementation-writable and no stub is needed.
- `CGO_ENABLED=0 GOPROXY=off go test -json ./packages/cue/evals -run '^Test_CUE_08[123]_'` compiled and exercised the public facade. CUE-081 reached `SCRIPT_FAILED` for the missing `take.audio` and `listen` bindings. CUE-082 reached `SCRIPT_FAILED` for the undefined `audio` namespace and the same missing bindings. CUE-083 reached `SCRIPT_FAILED` resolving `listen`. All six new top-level evals failed on the current implementation.
- `CGO_ENABLED=0 GOPROXY=off fireweed verify immutable-clips` passed in the evals phase and accepted the fail-first evidence. It reported existing B02 case-count warnings for CUE-005, CUE-013, CUE-018, and CUE-060.
- Implementation verification passed with `CGO_ENABLED=0 GOPROXY=off fireweed verify immutable-clips`, `CGO_ENABLED=0 GOPROXY=off go test ./...`, and all six targeted CUE-081 through CUE-083 evals. Fireweed reported the same four existing B02 case-count warnings.
- An offline CLI smoke check covered idempotent listen-only apply, nested and direct frame selection, scoped handle inspection, partial WAV export, budget failures, late script failure, eval output isolation, and rejection of damaged cached audition media.

## Audit

No findings; checked CUE-081, CUE-082, CUE-083
## Provenance

- evals 2026-12-22T15:18:05.322516Z agent=manual fireweed=0.3.1 playbook=5e05bacdae954379b468564c11429c5532016e26a7afbcd418f9bdb9441e151c tests=568 failing=27 passing=537
- audit 2026-12-22T15:18:33.566196Z agent=codex fireweed=0.3.1 playbook=af82dfbbb21a41a13c693f48de95ff7540e3b1a20f18c8f6a1a65e0106b7dc96 tests=0 failing=0 passing=0
- impl 2026-12-22T15:26:03.014828Z agent=manual fireweed=0.3.1 playbook=5f856d6bcab308b9ff1a8a7c03b9d2547744112aba81dd30dea8f61ec8062b03 tests=568 failing=0 passing=564

