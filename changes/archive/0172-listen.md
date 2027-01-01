---
audit_rounds: 1
module: cue
phase: applied
run: 20270101T020801-33eb3045e2559f33cf465c0d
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

### CUE-454
`cue listen` MUST return the requested half-open range as a WAV, with the ID, label, stage, actual interval and source. A range outside the audio fails. It works for a sound file outside a project.

### CUE-455
By default a page MUST be 16 kHz mono and at most 20 seconds, with `--stereo` at most 3.5 seconds at 48 kHz. Levels aren't changed. If a mono mix would cancel, the page uses the stronger channel and says so.

### CUE-456
The pages of a recording MUST cover every frame, including the last, with 2 seconds of overlap. Page numbers mean the same thing each time for the same audio. A damaged page file is made again from the original.

### CUE-457
A reel MUST play its clips in order with 180 ms between them, and return where each label starts and ends, both in the reel and in its source.

### CUE-458
`listen()` in a script MUST return only the audio it was given, with its ID, label, stage and range. `cue listen ID` in a new process plays the same samples, also for a change that was never applied.

### CUE-459
`review.compare` MUST return a labeled reel of the same passage before and after. With `match_levels=True` it evens out the levels, keeps the balance between channels and reports each gain.

### CUE-460
Joining the pages of a range in order, without their overlap, MUST give the same samples as converting the range once, except in a page that says it used the stronger channel. Each page makes that choice from its own audio alone.

### CUE-461
A returned file MUST stay available for at least one hour after Cue last returned it. Asking for the same audio again returns the same URL. Cue later deletes only files that it made for playback.

### CUE-462
Playback files MUST be readable only by the user, in the user's cache directory, or in a private temporary directory if that one can't be used. If neither works, `PLAYBACK_STORE_FAILED` recommends setting `XDG_CACHE_HOME`.

### CUE-463
Only `cue attest heard` MUST add a heard report. It stores the exact recording, range, stage and note, and labels them as reported by the agent. A report on a reel counts for each source range that the reel played. Playing, rendering or fetching audio never adds one. A blank note fails.

### CUE-464
Coverage MUST be the union of the heard ranges, so an overlap counts once. It tells unknown, partial and complete apart and gives the first range not heard. It belongs to one recording and stage, and never carries over to different audio.

### CUE-465
Withdrawing a report MUST remove only that report from coverage. A range that another report covers still counts. The report stays in the history with its reason, and the same range can be reported again.

### CUE-466
An unknown report MUST fail with `OBSERVATION_NOT_FOUND` and a blank reason with `REASON_REQUIRED`. Withdrawing twice returns the first reason. Neither a report nor its withdrawal changes a decision, an issue or the project's content.

### CUE-467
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

- For a compact page, use the stronger channel when the peak of the average is at most one tenth of either channel's strongest peak. Measure only the selected page.

- Split an audio ID's range into shorter pages when fetching it in stereo would otherwise exceed the playback page limit. A script preview of a longer clip returns its first page and a continuation.

## Notes

Listening is never recorded as heard. Only the agent's own report does that.

Public command evals compiled with CGO disabled and provider keys unset. Each of CUE-454 through CUE-467 failed on missing listening, review or attestation behavior. The existing CUE-018 and CUE-383 command-list evals passed using independent playback and withdrawal probes. The baseline still skipped CUE-384's playable-audio eval and CUE-393's heard-report eval. Both must run once the listen operation is advertised.

The audio evals generate synthetic PCM and read the returned WAV files. Paging compares against one conversion of the selected source frames and compares overlap samples directly. The storage and handle evals inject time through the facade and reopen playback in a new process. They isolate cache and temporary paths. The writable command, script host and project implementation zones can provide the missing behavior through the existing public facade.

The render observation probe is gated on `edit-performances`. The decision-preservation and decision-on-change playback probes are gated on `policy-and-decisions`. The issue-preservation and issue evidence playback probes are gated on `issues`. Each requirement also has reachable baseline evals. The decision probe uses the approved decision target of a change containing the exact preview because the queued decision interface has no direct audio ID target.

The CUE-458 correction compares each script result sample for sample with default playback of a synthetic WAV cropped independently to the requested source interval. The focused CUE-458 eval compiled with CGO disabled and provider keys unset, then failed on the baseline because the script has no `listen` operation.
Implementation verification used synthetic fixtures with CGO disabled and provider keys unset. The focused CUE-018, CUE-383, CUE-384, CUE-393 and CUE-454 through CUE-467 evals passed. The playable-audio eval and heard-report apply eval both executed. The conditional render, decision and issue probes remain gated on their queued changes.

Direct MP3 playback uses indexed mix reads and retains the trimmed native frame coordinates. An offline smoke check played a late range after an intentionally undecodable first MPEG frame. It also checked exact Xing delay and padding against the untrimmed PCM, 44.1 kHz page lengths and shared overlap samples, and page-local stronger-channel downmix. The focused CUE-454 through CUE-467 evals passed after the indexed reader change.

## Provenance

- evals 2027-01-01T02:19:42.949882709Z agent=codex-gpt-6-2-sol-high delivery=host fireweed=0.3.2 playbook=8166530e0229b7590dd653f9fa89410297de4d1dc86a99a4be123a7c6c8208a6 tests=450 failing=35 passing=401
- audit 2027-01-01T02:20:22.576936063Z agent=codex-gpt-6-3-astra-high delivery=host fireweed=0.3.2 playbook=d07165ee60a1dfc33c7fb7539847425d0d782bf03907a858ad0efd72bb5ac5e3 tests=0 failing=0 passing=0
- evals 2027-01-01T02:22:44.722768848Z agent=codex-gpt-6-2-sol-high delivery=host fireweed=0.3.2 playbook=8166530e0229b7590dd653f9fa89410297de4d1dc86a99a4be123a7c6c8208a6 tests=450 failing=35 passing=401
- audit 2027-01-01T02:23:09.282042908Z agent=codex-gpt-6-3-astra-high delivery=host fireweed=0.3.2 playbook=d07165ee60a1dfc33c7fb7539847425d0d782bf03907a858ad0efd72bb5ac5e3 tests=0 failing=0 passing=0
- impl 2027-01-01T02:39:04.380444711Z agent=codex-gpt-6-2-sol-high delivery=host fireweed=0.3.2 playbook=207a5c2f00b27912675d61410b96197c1266336521f13d85cf071b47c901ffad tests=452 failing=0 passing=440

## Audit

No findings; checked CUE-454, CUE-455, CUE-456, CUE-457, CUE-458, CUE-459, CUE-460, CUE-461, CUE-462, CUE-463, CUE-464, CUE-465, CUE-466, CUE-467
