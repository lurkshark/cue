---
module: cue
---

## Motivation

A director must hear a line start when the recording starts. MP3 encoders add silence before and after the audio and usually record how much in the file. Cue ignores that, so a tone placed at exactly 500 ms starts at 547 ms in a 48 kHz file, 551 ms at 44.1 kHz and 570 ms at 24 kHz. Every clip is also 56 to 97 ms too long. Paid recordings are requested as MP3, so the gap can reach every line, pause and effect in a scene.

## Interface

`cue probe` and `cue show take:ID` add `start_trim_frames` and `end_trim_frames`, the encoder silence Cue left out at each end. Both are null for WAV files and when an MP3 doesn't state it. `frames`, `duration_ms` and every position count from the first frame after the trim.

## Added

### new:mp3-start
When an MP3 states its encoder delay and padding, Cue MUST leave both out everywhere it reads the file. Frame zero is the first frame given to the encoder, and the frame count equals the original count.

### new:mp3-unknown-start
When an MP3 doesn't state its delay and padding, or states values that don't fit its length, Cue MUST decode the whole file as before and report both trim fields as null.

## Modified

## Removed

## Decisions

## Notes

The values are in the LAME part of the Xing or Info header. With `go-mp3`, the audio starts after one frame for the header, the stated delay and 529 frames of decoder delay. A scratch copy using that formula placed the tone at 500.0 ms and gave a 1000.0 ms clip at 48, 44.1, 24 and 22.05 kHz.

Every reader must use the same trim. Cue compares a take's stored frame count with a fresh decode and reports `STALE_AUDIO_SOURCE` when they differ. Projects made before this change don't need to keep working.

The MP3 in `testdata/radio` has no header, so it can't show the problem. Generate an encoded tone with a header and keep it under `evals/`.

Nobody has checked whether OpenRouter and fal send this header. Files without it keep their silence.
