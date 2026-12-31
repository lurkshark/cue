---
module: cue
---

## Motivation

Before listening, an agent narrows down where to listen. #59 asked for script access to every analysis. In the design these are functions that also work on a loose file. One name can also be spoken in ten scenes by four voices, and agents need to hear every use side by side, with or without a transcript.

## Interface

- `review.analyze(audio, start_ms=, end_ms=)` returns levels, quiet spans, tones and attacks.
- `review.windows(audio, focus=)` returns ranges to listen to. `focus` is `endings`, `attacks`, `tones` or `quiet`.
- `review.find(sample, audio)` returns places that resemble a sample.
- `take.set_mark(name, start_ms, end_ms=)` confirms where a line or an event is. `take.marks` lists marks and `take.marker(name)` returns one.
- `cue check scene:ID` adds `final_pause`.

- `take.set_transcript(data)` attaches a transcript with word or segment times. `take.transcript` returns words, estimated line positions and differences from the script.
- `review.term(term, at=)` and `review.voice(voice, at=)` return the uses of a term or the lines of a voice with their audio where a position is known.
- The built-in recipes `@builtin/compare-term` and `@builtin/compare-voice` play them.

## Added

### new:was-cue-048
`review.analyze` MUST measure any audio value, including staged edits and files outside a project, and report times from the start of that value. Without a range it covers the whole value.

### new:was-cue-050
`review.windows` MUST return labeled ranges with their positions, ready to pass to `listen`. Endings include the last spoken passage. Silence has no events.

### new:was-cue-051
`review.find` MUST rank the matches and mark weak ones as uncertain. A match is never treated as a placement, a mark or a decision.

### new:was-cue-052
For an effect and a line of the same scene, `review.gap(scene, effect, line)` MUST return the planned and the actual distance in signed milliseconds, positive when the effect comes first, and say whether each position is confirmed, estimated or unknown.

### new:was-cue-114
A mark MUST belong to one take, at positions on that take's own clock. Marks on dialogue lines and on named events are kept through restarts. A mark outside the recording fails.

### new:was-cue-354
When a scene ends in a pause, `cue check` MUST compare the requested pause with the sound left after the last audible event of its selected take. Pauses in a row add up, and music cues don't count. Layered scenes and damaged takes have no `final_pause`.

### new:was-cue-355
The pause MUST be `short` if less than half of it is there and `met` otherwise. It is `unclear` when the recording doesn't end in measurable quiet. A confirmed mark for the last line is used before a measurement.

### new:was-cue-359
A short or unclear pause MUST NOT change the exit code, readiness, an approval or an issue. The report has audio from before the last event to the real end of the take.

### new:was-cue-041
`take.set_transcript` MUST accept `{"segments": [{"start_ms", "end_ms", "text"}]}`, where a segment can be a single word, and attach it to that exact take. Its words are matched to the scene's lines in order, and repeated phrases keep their own positions. Times that contradict each other or lie outside the recording fail.

### new:was-cue-042
Differences MUST be listed as substitutions, omissions and additions with their line, voice and range. A position from a transcript is marked as estimated. Neither a match nor a difference counts as heard or verified.

### new:was-cue-043
Without chosen ranges, `review.voice` MUST take one passage from each scene the voice speaks in, preferring marks and then transcript estimates. Scenes without a position are listed as skipped.

### new:was-cue-046
`review.term` MUST find every use of the term in the script, in order, whatever a transcript says, with its scene, line, voice and context. Ranges in `at` replace estimates.

### new:was-cue-047
Uses without a known position MUST be returned next to the playable ones and marked as untimed. If none can be played, the result still lists them all.

### new:audio-budget
Playing or measuring in a script MUST count only the audio decoded for that range. A ten-second clip near the end of an hour of audio works within the default limits. When the budget runs out, `LIMIT_EXCEEDED` names `cue check` or `cue render` if either can do the work. The total length of the clips that a script returns is limited too.

## Modified

## Removed

## Decisions

- Confirmed timing for a line belongs to one exact take. Authored script times and general listening reports never count as confirmed timing.

- An audition excerpt around a detected event or ending includes 350 ms on each side, clipped at the recording's boundaries.

- Estimate when a sound starts from the nearest attack candidate within 1,000 ms of its planned start, preferring the earlier one on a tie. Without evidence, report its position as unavailable.

- A scripted final pause is met if the take leaves at least half of the requested time, because generated performances don't time pauses exactly. Report both times.

- Never use a transcript as evidence of a final pause. Its segment times are estimates and often run past the last word.

- A final pause doesn't count if an ambience cue follows it, because an integrated recording includes ambience. A music cue after the pause doesn't matter.

- A transcript belongs to one performance take and the scene script that was current when it was added. Older transcripts stay readable after script edits or later transcripts.

## Notes
