---
module: cue
already_satisfied:
    - new:captured-clock
---

## Motivation

A director must hear a line start when the recording starts. MP3 encoders add silence before and after the audio and usually record how much in the file. Cue ignores that, so a tone placed at exactly 500 ms starts at 547 ms in a 48 kHz file, 551 ms at 44.1 kHz and 570 ms at 24 kHz. Every clip is also 56 to 97 ms too long. Paid recordings are requested as MP3, so the gap can reach every line, pause and effect in a scene.

## Interface

`cue probe` and `cue show take:ID` add `start_trim_frames` and `end_trim_frames`, the encoder silence Cue left out at each end. Both are null when the file doesn't state it, for WAV files, and for recordings captured before this change. `frames`, `duration_ms` and every position count from the first frame after the trim.

## Added

### new:mp3-start
When an MP3 states its encoder delay and padding, Cue MUST leave both out everywhere it reads the file. Frame zero is the first frame given to the encoder, and the frame count equals the original count.

### new:mp3-unknown-start
When an MP3 doesn't state its delay and padding, or states values that don't fit its length, Cue MUST decode the whole file as before and report both trim fields as null.

### new:captured-clock
A recording, sound or sample captured before this change MUST keep its frame count, marks and positions. A project made earlier still plays, edits and renders, and trimming MUST NOT change its audio or fail its cold check.

### new:recapture-clock
Importing an older recording's file again under a new ID MUST give the new take the trimmed clock, and MUST NOT change the older take. Repeating the original import with the same ID still returns the original take.

## Modified

## Removed

## Decisions

## Notes

The values are in the LAME part of the Xing or Info header. With `go-mp3`, the audio starts after one frame for the header, the stated delay and 529 frames of decoder delay. A scratch copy using that formula placed the tone at 500.0 ms and gave a 1000.0 ms clip at 48, 44.1, 24 and 22.05 kHz.

Store whether a recording was trimmed with the recording itself. Media files are shared by digest, so the digest can't decide it. The scratch copy trimmed every file, and an existing project then rejected its own MP3 takes with `STALE_AUDIO_SOURCE`, because Cue compares the stored frame count with a fresh decode.

For new:captured-clock, create a small project containing an MP3 take, a mark, an edit and a rendered program with the code as it is before this change, and keep it under `evals/`. Use a 48 kHz MP3 with a header, because a later change to sample-rate conversion alters renders of other rates. The MP3 in `testdata/radio` has no header, so it can't show the problem. Add an encoded tone with a header.

Trims in a `check --lines` plan count from the new start, because a plan names files and has no captured clock. An older plan that cuts an MP3 with a header plays about 50 ms later in the recording.

Nobody has checked whether OpenRouter and fal send this header. Files without it keep their silence.
