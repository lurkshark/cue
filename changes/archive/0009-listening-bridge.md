---
module: cue
phase: applied
run: 20261222T093150-f76395aff4b80322862dd796
---

## Motivation

Spoken takes exceeded the receiving agent's tool limit. Short playback must preserve identity and stereo when requested.

## Interface

cue listen FILE [START_MS END_MS] [--compact|--stereo] [--part N] [--out NEW.wav] [--max-bytes N].

Use the retained cue.Run or cue.RunWith boundary. See cue-design.md §§ 5, 7.

## Added

### CUE-023
listen MUST decode valid half-open windows, return source identity, actual frame interval, duration and label. --out writes a new playable WAV, never overwrites. Reject invalid bounds and conflicting flags without a partial file. Preserve exact samples from a 48 kHz stereo PCM16 master in stereo mode. Include a brief reminder to choose a remedy under the applicable policy before correcting a defect. Playback grants no approval. Standalone listening requires no project.

### CUE-024
Default compact playback MUST return a bounded 16 kHz mono PCM WAV audio_url up to 20 seconds with declared mix method. If averaging cancels an active stereo signal use a stronger channel and disclose it. Preserve a quiet ending rather than normalizing it away.

### CUE-025
Stereo parts MUST cover the requested range in ordered contiguous windows of at most 3500 ms. Honor supplied whole-response byte budgets including encoding and metadata by shortening with continuation or returning a recoverable handle. For impossibly small limits return a size error. Never emit truncated base64 or silently omit a tail.

## Modified

## Removed

## Decisions

- Listen results report the source file byte hash as `digest`, the source clock as `source_sample_rate`, and the half-open source interval as `start_frame` and `end_frame`. Each millisecond boundary selects the first source frame at or after that time, with rounded-up EOF resolving to the exact last frame boundary. Report `duration_ms` rounded up from the actual frame count.

- Compact playback reports `mix_method` as `mono`, `average`, `left`, or `right`. Treat an average within half a PCM16 sample of silence as canceled when the stereo signal is active, and select the channel with the stronger peak in the source interval. Either channel may be selected on a tie.

- Stereo parts are numbered from 1 within the requested range, and omitting `--part` starts at part 1. Without a byte budget, stereo parts span 3500 ms each except for the final part.

- An inline response with a remaining tail gives a runnable `next_args` continuation. If a budgeted result returns only a handle, `next_args` retrieves the reported range, with `<path>` as the placeholder if it writes a fresh WAV. Use `AUDIO_RESPONSE_TOO_LARGE` when the limit cannot fit a recoverable response.

- Stereo playback uses 48 kHz PCM16 and duplicates mono into both channels. A part cap that falls between source frames rounds down to a whole frame.

- Compact clips are also addressable with `--part`. When `--out` saves a part with audio remaining, `next_args` continues inline. When an inline byte budget shortens a part, `next_args` starts a new requested range at the exact cut and retains the budget.

## Notes

- `CGO_ENABLED=0 go test -count=1 -json ./packages/cue/evals -run '^Test_CUE_02[345]_'` compiled and failed all seven new evals across the three assigned IDs. Valid listen invocations returned `USAGE`, and the listen help topic was unavailable.
- `CGO_ENABLED=0 go test -count=1 ./... -skip '^Test_CUE_02[345]_'` and `go run .fireweed/hooks.go boundaries` passed. The default Go build cache was outside the writable sandbox, so verification used a temporary `GOCACHE`.
- The existing dispatcher supplies the fail-first behavior. Standalone dispatch and help can land in disposable `packages/cue/internal/entry/run.go` and `packages/cue/internal/entry/help.go`. Window decoding, WAV output and compact mixing can land under `packages/cue/internal/media/`, with part selection, continuation and response sizing under `packages/cue/internal/entry/`. The retained API needs no changes.
- `fireweed verify listening-bridge` and `CGO_ENABLED=0 go test -count=1 ./...` passed using a writable temporary `GOCACHE` and `GOPROXY=off`. Fireweed reported case-count warnings on CUE-005, CUE-013, and CUE-018.
- A CLI smoke check covered contiguous stereo parts at 44,101 Hz, budgeted WAV recovery with the same digest and frame interval, and a size error that left the requested output path untouched.
## Audit

No findings; checked CUE-023, CUE-024, CUE-025
## Provenance

- evals 2026-12-22T09:38:35.728509Z agent=codex fireweed=0.3.1 playbook=5e05bacdae954379b468564c11429c5532016e26a7afbcd418f9bdb9441e151c tests=152 failing=11 passing=140
- audit 2026-12-22T09:38:54.758632Z agent=codex fireweed=0.3.1 playbook=af82dfbbb21a41a13c693f48de95ff7540e3b1a20f18c8f6a1a65e0106b7dc96 tests=0 failing=0 passing=0
- impl 2026-12-22T09:44:48.446524Z agent=codex fireweed=0.3.1 playbook=5f856d6bcab308b9ff1a8a7c03b9d2547744112aba81dd30dea8f61ec8062b03 tests=162 failing=0 passing=161

