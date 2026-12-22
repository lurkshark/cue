---
module: cue
---

## Motivation

A long room tone should continue behind speech without obscuring words or clicking at a loop boundary.

## Interface

Layered draft extensions until, crossfade_ms, duck_db, tail_ms. Inspect active speech and resolved layer spans in mix-check.

Use the retained cue.Run or cue.RunWith boundary. See cue-design.md §§ 6–9.

## Added

### new:beds-and-ducking-bed
Cue MUST repeat ambience to an explicit end anchor, using equal-power overlap and trimming the final repetition to the requested frame. Require enough source for both edges, at least three fade lengths. Reject an empty loop, an end before start and unsupported negative fade.

### new:beds-and-ducking-duck
A negative duck_db MUST lower only the configured layer during speech, with 20 ms detection windows, merged short breaks below 500 ms, an anticipatory ramp up to 120 ms and recovery over 400 ms. Expose active spans. Preserve levels when disabled and avoid treating an empty tail as speech.

## Modified

## Removed

## Decisions
