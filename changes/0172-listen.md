---
module: cue
---

## Motivation

Listening should take one command that hands over one page at a time, and scripts should hand back short labeled clips. Today that is spread over `listen`, `review`, `reel`, `compare` and `audition`, with four ways to ask for a file. Cue can't know what an agent heard. An agent that has heard a page says so, and Cue keeps track of what is left.

## Interface

- `cue listen REF|ID [--page N] [--start MS --end MS] [--stereo]` returns `audio`, `label`, the range, `page`, `pages` and, for a scene, the cues in that range. `REF` is `take:ID`, `sound:ID`, `scene:ID` for what the scene plays now, or a path to a file.
- `listen(audio, label=)` in a script adds an entry to the run's `audio`.
- `review.reel(clips, labels=)` and `review.compare(before, after, start_ms=, end_ms=)` build audio for comparing.

Each result has an ID such as `a_12` and a `file://` URL.

- `cue attest heard ID --note TEXT` records that the agent heard all of that audio.
- `cue attest heard REPORT --withdraw --reason TEXT` takes a report back.
- `project.status()` and `scene.listening` give coverage. `project.reports` lists the reports.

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
Joining the pages of a range in order, without their overlap, MUST give the same samples as converting the range once, except in a page that says it used the stronger channel. Each page makes that choice from its own audio alone.

### new:was-cue-254
A returned file MUST stay available for at least one hour after Cue last returned it. Asking for the same audio again returns the same URL. Cue later deletes only files that it made for playback.

### new:was-cue-255
Playback files MUST be readable only by the user, in the user's cache directory, or in a private temporary directory if that one can't be used. If neither works, `PLAYBACK_STORE_FAILED` recommends setting `XDG_CACHE_HOME`.

### new:was-cue-035
Only `cue attest heard` MUST add a heard report. It stores the exact recording, range, stage and note, and labels them as reported by the agent. A report on a reel counts for each source range that the reel played. Playing, rendering or fetching audio never adds one. A blank note fails.

### new:was-cue-036
Coverage MUST be the union of the heard ranges, so an overlap counts once. It tells unknown, partial and complete apart and gives the first range not heard. It belongs to one recording and stage, and never carries over to different audio.

### new:was-cue-315
Withdrawing a report MUST remove only that report from coverage. A range that another report covers still counts. The report stays in the history with its reason, and the same range can be reported again.

### new:was-cue-318
An unknown report MUST fail with `OBSERVATION_NOT_FOUND` and a blank reason with `REASON_REQUIRED`. Withdrawing twice returns the first reason. Neither a report nor its withdrawal changes a decision, an issue or the project's content.

### new:audio-ids
An audio ID MUST name exact audio and a range. It stays usable for seven days, or as long as a change, a decision, an issue or a heard report refers to it. An unknown or expired ID, or one from another project, fails and says how to get a new one.

## Modified

## Removed

## Decisions

- A millisecond boundary selects the first source frame at or after that time, and an end rounded up past the end of the file selects the last frame boundary. Durations in milliseconds round up.

- Stereo playback uses 48 kHz PCM16 and duplicates mono into both channels.

- A handle identifies exact audio bytes. If a loose source file has changed since the handle was issued, refuse playback instead of playing different audio.

- Preview level matching applies one gain to each excerpt so that its louder channel's sample peak reaches −6 dBFS. A silent excerpt gets no gain.

- Listening reports, approvals, spending and pronunciation exceptions don't change the project's content revision.

- Listening coverage of a recording is unknown without a report, and otherwise partial or complete. Measure it in frames of the recording that was heard.

- A listening report can be withdrawn even if its audio is missing or altered, because withdrawing removes a claim and doesn't make one.

- Accept a listening report for a whole take. Cue can't tell what the listener heard, and a short take is often heard in one go.

## Notes

Listening is never recorded as heard. Only the agent's own report does that.
