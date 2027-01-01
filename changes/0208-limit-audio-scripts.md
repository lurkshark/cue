---
module: cue
fixes:
  - CUE-387
  - CUE-395
---

## Motivation

The design promises that every script has finite limits, and agents rely on them to get an answer back. Audio work escapes them. One measurement ran for 35 seconds under the 15-second limit, and over MCP it continued after the client canceled the call.

## Interface

Decoding, mixing, analyzing and listening in a script count toward its time limit. Two things stay outside it, as now: waiting for the catalog, and the one read that checks an added take, sound or reference.

When time runs out, `LIMIT_EXCEEDED` names `time`, and also `cue check` or `cue render` if either can do the work. Audio that is too complex to read names `memory`. Ending a run with Ctrl-C and canceling an MCP call both stop the audio work too.

## Added

### new:stop-audio-work
When a script reaches its time limit or its caller cancels it, its audio work MUST stop within a second. The run saves no change and returns no audio.

## Modified

## Removed

## Decisions

## Notes

`pauseAudioClock` in `packages/cue/internal/scripthost/host.go` stops the clock around most audio operations. Keep the pause only for the exceptions above. `audioReadOptions` in `passage_audio.go` checks the limits only when source audio is decoded, so pass the run's context to `packages/mix`, which can be canceled after the change `stop-audio-reads`.

Cases that ran past the limit at `395386e`:

- `review.analyze(audio.silence(...))` with a very long silence
- `repeat` with a very large count, followed by `listen`
- `a = a.mix(a)` repeated 18 to 30 times, followed by `listen`

Lower the limits with `CUE_HOST_LIMITS` to keep the tests fast. As a control, a ten-second clip near the end of an hour of audio still works within the default limits (CUE-481), and adding an hour-long file still works (CUE-453). For MCP, cancel a call and check that the next one is answered promptly.
