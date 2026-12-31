---
module: cue
---

## Motivation

Listening should take one command that hands over one page at a time, and scripts should hand back short labeled clips. Today that is spread over `listen`, `review`, `reel`, `compare` and `audition`, with four ways to ask for a file.

## Interface

- `cue listen REF|ID [--page N] [--start MS --end MS] [--stereo]` returns `audio`, `label`, the range, `page`, `pages` and, for a scene, the cues in that range. `REF` is `take:ID`, `sound:ID`, `scene:ID` for what the scene plays now, or a path to a file.
- `listen(audio, label=)` in a script adds an entry to the run's `audio`.
- `review.reel(clips, labels=)` and `review.compare(before, after, start_ms=, end_ms=)` build audio for comparing.

Each result has an ID such as `a_12` and a `file://` URL.

## Added

### new:was-cue-023
`cue listen` MUST return the requested half-open range as a WAV, with the ID, label, stage, actual interval and source. A range outside the audio fails. It works for a sound file outside a project.

### new:was-cue-024
By default a page MUST be 16 kHz mono and at most 20 seconds, with `--stereo` at most 3.5 seconds at 48 kHz. Levels aren't changed. If a mono mix would cancel, the page uses the stronger channel and says so.

### new:was-cue-034
The pages of a recording MUST cover every frame, including the last, with 2 seconds of overlap. Page numbers mean the same thing each time for the same audio. A damaged page file is made again from the original.

### new:was-cue-038
A reel MUST play its clips in order with 180 ms between them, and return where each label starts and ends, both in the reel and in its source.

### new:was-cue-083
`listen()` in a script MUST return only the audio it was given, with its ID, label, stage and range. `cue listen ID` in a new process plays the same samples, also for a change that was never applied.

### new:was-cue-133
`review.compare` MUST return a labeled reel of the same passage before and after. With `match_levels=True` it evens out the levels, keeps the balance between channels and reports each gain.

### new:was-cue-250
Joining the pages of a range in order, without their overlap, MUST give the same samples as converting the range once.

### new:was-cue-254
A returned file MUST stay available for at least one hour after Cue last returned it. Asking for the same audio again returns the same URL. Cue later deletes only files that it made for playback.

### new:was-cue-255
Playback files MUST be readable only by the user, in the user's cache directory, or in a private temporary directory if that one can't be used. If neither works, `PLAYBACK_STORE_FAILED` recommends setting `XDG_CACHE_HOME`.

### new:audio-ids
An audio ID MUST name exact audio and a range. It stays usable for seven days, or as long as a change, a decision, an issue or a heard report refers to it. An unknown or expired ID, or one from another project, fails and says how to get a new one.

## Modified

## Removed

## Decisions

- A millisecond boundary selects the first source frame at or after that time, and an end rounded up past the end of the file selects the last frame boundary. Durations in milliseconds round up.

- Stereo playback uses 48 kHz PCM16 and duplicates mono into both channels.

- A handle identifies exact audio bytes. If a loose source file has changed since the handle was issued, refuse playback instead of playing different audio.

- Preview level matching applies one gain to each excerpt so that its louder channel's sample peak reaches −6 dBFS. A silent excerpt gets no gain.

## Notes

Listening is never recorded as heard. The next change adds the report.
