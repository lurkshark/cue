---
module: requests
---

## Motivation

An explicitly scripted radio can be part of the scene while the dramatic underscore stays out of the recording.

## Interface

Expose a boolean `diegetic` on request cues. It denotes music audible within the story. Only an effect or ambience may carry it. Treat a missing flag as false.

## Added

### new:music-direction
With no flagged embedded cue Seed MUST retain its instruction against music. With one or more, permit only those named in-world sources and still exclude underscore. Keep all spoken references to music intact. Never infer intent from dialogue or sound descriptions.

### new:isolated-music
An isolated flagged Seed sound MUST request just the described in-world music without score or cast. Without the flag, exclude music. Changing its flag changes only that request. Reject a flag on dialogue, a pause or score. For an unsupported route, name the cue and reason.

## Modified

## Removed

## Decisions

## Notes

Compare a radio embedded in the performance, a separate radio and an imported radio. Use the same words with the flag off. A score cue with conflicting directions never enters the prompt.
