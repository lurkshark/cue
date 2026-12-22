---
module: cue
---

## Motivation

An inconsistent WAV header can make a player disagree with the director about timing. Check the declared PCM layout before accepting or storing a take. The director also needs to know when a path is a directory instead of a recording.

## Interface

Exercise cue.Run with probe and import take. Keep the shared PCM reader and excerpt writer independent of project state and command parsing.

## Added

### new:pcm-layout
For 16-bit PCM, a byte rate inconsistent with sample rate and frame width, or a data chunk before the format chunk, MUST fail probe and import take with nonzero exit, error.code INVALID_AUDIO and no frames. Preserve next and allow a corrected import.

### new:audio-path
A directory supplied as a recording MUST fail probe and import take with nonzero exit and error.code AUDIO_UNREADABLE, with a hint to choose a file. Preserve next.

## Modified

## Removed

## Decisions
