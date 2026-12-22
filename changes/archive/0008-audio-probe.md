---
module: cue
phase: applied
run: 20261222T092216-0ca53d8984a7de6ad48fb99e
---

## Motivation

A long take or final program should be inspectable before any project exists.

## Interface

cue probe FILE on mono and stereo PCM WAV and MP3. Include noncanonical RIFF chunks and long input.

Use the retained cue.Run or cue.RunWith boundary. See cue-design.md §§ 5, 7.

## Added

### CUE-020
probe MUST report input sample rate, decoded channels, frame count per channel, duration_ms rounded upward, byte digest, absolute peak and downmixed peak for PCM16 WAV. Honor ancillary chunks and odd padding. Distinguish nearly canceled stereo from actual silence.

### CUE-021
For MP3 probe MUST measure decoded audio, including both channels, and support files longer than a single audition without returning samples. Probe uses caller paths independently of project state.

### CUE-022
Missing files, unsupported formats, truncated PCM, partial final frames and undecodable streams MUST give distinguishable actionable failures with no misleading successful metadata or modifications.

## Modified

## Removed

## Decisions

- The probe JSON reports `sample_rate` in Hz and uses `channels`, `frames`, `duration_ms`, `digest`, `peak`, and `downmixed_peak` as its other measurement keys. Mono MP3 reports one channel even if the decoder expands it internally.
- Peaks are linear amplitudes relative to full scale, with PCM16 samples scaled by 32768. The stereo downmix peak is taken after averaging each frame's signed samples with equal weights.
- Each of the five failure categories in CUE-022 has its own `error.code`. A WAV whose declared PCM bytes are missing is truncated, while a complete data chunk ending mid-frame has a partial final frame.
- Probe recognizes WAV and MP3 by content. A `.mp3` file with an unrecognizable header is reported as undecodable, and an MP3 stream that changes sample rate or channel count is rejected because the result describes a single format.

## Notes

- `CGO_ENABLED=0 go test -count=1 ./packages/cue/evals -run '^Test_CUE_02[012]_' -v` compiled and failed for all three assigned IDs. WAV and MP3 probes returned `USAGE`, probe help was unavailable, and the five invalid inputs shared the generic `USAGE` diagnostic.
- `CGO_ENABLED=0 go test -count=1 ./... -skip '^Test_CUE_02[012]_'` and the Fireweed boundary check passed. Verification used a temporary Go build cache because the default cache was outside the writable sandbox.
- The generated MP3s were checked offline. The stereo file decodes to 1,874,304 frames per channel at 48 kHz, with signal beginning after a 36-second silent lead-in. The mono file decodes to 4,608 silent frames at 48 kHz.
- Implementation can route the project-independent command in disposable `packages/cue/internal/entry/run.go`, register its help in `packages/cue/internal/entry/help.go`, and add the media measurement and diagnostics in new disposable files under `packages/cue/internal/`. The existing dispatcher provides the fail-first behavior, so no temporary stub is needed.
- The assigned evals, `CGO_ENABLED=0 go test -count=1 ./...`, and `fireweed verify changes/0008-audio-probe.md` passed offline with a temporary Go build cache. Fireweed warned about existing eval counts for CUE-005, CUE-013, and CUE-018.
- Offline CLI checks covered ID3 tags, MPEG-2 audio, truncation after a valid MP3 frame, and extensible PCM16 WAV with trailing bytes included in the digest. The pinned MP3 decoder supports MPEG-1 and MPEG-2 Layer III and rejects MPEG-2.5 and free-bitrate streams.

## Audit

No findings; checked CUE-020, CUE-021, CUE-022
## Provenance

- evals 2026-12-22T09:26:28.367516Z agent=codex fireweed=0.3.1 playbook=5e05bacdae954379b468564c11429c5532016e26a7afbcd418f9bdb9441e151c tests=141 failing=14 passing=126
- audit 2026-12-22T09:26:48.060758Z agent=codex fireweed=0.3.1 playbook=af82dfbbb21a41a13c693f48de95ff7540e3b1a20f18c8f6a1a65e0106b7dc96 tests=0 failing=0 passing=0
- impl 2026-12-22T09:31:50.579978Z agent=codex fireweed=0.3.1 playbook=5f856d6bcab308b9ff1a8a7c03b9d2547744112aba81dd30dea8f61ec8062b03 tests=141 failing=0 passing=140

