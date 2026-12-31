---
module: cue
---

## Motivation

One name can be spoken in ten scenes by four voices. Agents need to hear every use side by side, with or without a transcript.

## Interface

- `take.set_transcript(data)` attaches a transcript with word or segment times. `take.transcript` returns words, estimated line positions and differences from the script.
- `review.term(term, at=)` and `review.voice(voice, at=)` return the uses of a term or the lines of a voice with their audio where a position is known.
- The built-in recipes `@builtin/compare-term` and `@builtin/compare-voice` play them.

## Added

### new:was-cue-041
A transcript MUST belong to one exact take. Its words are matched to the scene's lines in order, and repeated phrases keep their own positions. Times that contradict each other or lie outside the recording fail.

### new:was-cue-042
Differences MUST be listed as substitutions, omissions and additions with their line, voice and range. A position from a transcript is marked as estimated. Neither a match nor a difference counts as heard or verified.

### new:was-cue-043
Without chosen ranges, `review.voice` MUST take one passage from each scene the voice speaks in, preferring marks and then transcript estimates. Scenes without a position are listed as skipped.

### new:was-cue-040
`review.voice` MUST put the voice's listening samples first and then its selected performances, in scene order. Comparing never gives permission to send a sample to a provider.

### new:was-cue-046
`review.term` MUST find every use of the term in the script, in order, whatever a transcript says, with its scene, line, voice and context. Ranges in `at` replace estimates.

### new:was-cue-047
Uses without a known position MUST be returned next to the playable ones and marked as untimed. If none can be played, the result still lists them all.

## Modified

## Removed

## Decisions

- A transcript belongs to one performance take and the scene script that was current when it was added. Older transcripts stay readable after script edits or later transcripts.

## Notes
