---
module: cue
phase: applied
run: 20261227T042650-6d8bef2f0ac58133e94b82c5
---

## Motivation

A director must hear a line start when the recording starts. MP3 encoders add silence before and after the audio and usually record how much in the file. Cue ignores that, so a tone placed at exactly 500 ms starts at 547 ms in a 48 kHz file, 551 ms at 44.1 kHz and 570 ms at 24 kHz. Every clip is also 56 to 97 ms too long. Paid recordings are requested as MP3, so the gap can reach every line, pause and effect in a scene.

## Interface

`cue probe` and `cue show take:ID` add `start_trim_frames` and `end_trim_frames`, the encoder silence Cue left out at each end. Both are null for WAV files and when an MP3 doesn't state it. `frames`, `duration_ms` and every position count from the first frame after the trim.

## Added

### CUE-232
When an MP3 states its encoder delay and padding, Cue MUST leave both out everywhere it reads the file. Frame zero is the first frame given to the encoder, and the frame count equals the original count.

### CUE-233
When an MP3 doesn't state its delay and padding, or states values that don't fit its length, Cue MUST decode the whole file as before and report both trim fields as null.

## Modified

## Removed

## Decisions

## Notes

The values are in the LAME part of the Xing or Info header. With `go-mp3`, the audio starts after one frame for the header, the stated delay and 529 frames of decoder delay. A scratch copy using that formula placed the tone at 500.0 ms and gave a 1000.0 ms clip at 48, 44.1, 24 and 22.05 kHz.

Every reader must use the same trim. Cue compares a take's stored frame count with a fresh decode and reports `STALE_AUDIO_SOURCE` when they differ. Projects made before this change don't need to keep working.

The MP3 in `testdata/radio` has no header, so it can't show the problem. Generate an encoded tone with a header and keep it under `evals/`.

Nobody has checked whether OpenRouter and fal send this header. Files without it keep their silence.

The eval fixtures are synthetic 1 kHz tones encoded offline with LAME 3.100. The one-second inputs have active ranges at 0–50 ms, 500–700 ms, and 950–1,000 ms. The 48 kHz stereo fixture uses CBR at 128 kbps with an Info header. The 24 kHz mono fixture uses VBR quality 4 with an ID3v2 tag before Xing. The short 48 kHz stereo fixture contains 30 ms of tone and uses the same CBR settings. The evals derive missing and oversized trim cases from that file and recompute the LAME tag checksum for the oversized values.

Fail-first verification with `CGO_ENABLED=0 go test ./packages/cue/evals -run '^Test_CUE_(232|233)_' -count=1 -v` ran both tests and exited 1. CUE-232 got 50,688 frames and an onset at 547.083 ms at 48 kHz, and 25,920 frames and 570.104 ms at 24 kHz. The expected counts are 48,000 and 24,000, with onset at 500 ms within 1 ms. Cropping the current decoder output by the expected trims put both test onsets at 500.062 ms. CUE-233 decoded all 4,608 frames for each MP3 fallback case but omitted the explicit null trim fields in `probe` and `show`, including for WAV. Existing probe, listen, ingest, analysis, and mix evals selected by `^(Test_CUE_0(2[0-9]|30|48|49|8[5-9]|90)_)` passed. The runs used a writable temporary `GOCACHE` because the default cache was inaccessible in the sandbox.

Implementation can use `packages/cue/internal/media/mp3.go` for shared MP3 decoding, `analysis_source.go` in the same directory for analysis extent and windowing, and `probe.go` there for probe metadata. Retained take metadata can be handled in `packages/cue/internal/project/recording.go` and its catalog helpers. These paths are implementation-writable.

The MP3 decoder validates the trim against a bounded PCM prefix and withholds the trailing padding while streaming. The analysis extent uses the same Xing or Info tag and frame counts. Catalog schema version 2 stores the applied counts with each take and preserves existing records during the schema upgrade.

Both targeted evals and the full implementation `fireweed verify mp3-start-time` passed with CGO disabled and a writable temporary Go cache. The built CLI also upgraded a version 1 catalog without changing its WAV take receipt and preserved a trimmed MP3 take's metadata when saving a project copy.
## Audit

No findings; checked CUE-232, CUE-233
## Provenance

- evals 2026-12-27T04:33:30.917058Z agent=sh fireweed=0.3.1 playbook=5e05bacdae954379b468564c11429c5532016e26a7afbcd418f9bdb9441e151c tests=1489 failing=8 passing=1481
- audit 2026-12-27T04:33:51.894269Z agent=sh fireweed=0.3.1 playbook=af82dfbbb21a41a13c693f48de95ff7540e3b1a20f18c8f6a1a65e0106b7dc96 tests=0 failing=0 passing=0
- impl 2026-12-27T04:40:48.105734Z agent=sh fireweed=0.3.1 playbook=5f856d6bcab308b9ff1a8a7c03b9d2547744112aba81dd30dea8f61ec8062b03 tests=1489 failing=0 passing=1489

