---
module: audio
---

## Motivation

A director needs the same peak control on a complete program as on a short preview. Keeping every input sample, output sample and envelope in memory at once makes the limit depend on the duration of the program.

## Interface

Provide a streaming form of LimitTruePeak for 48 kHz stereo. The caller supplies consecutive blocks and receives completed output blocks during processing, then finishes the stream to receive its tail and maximum reduction. The caller may reuse input storage. Keep the existing complete-program API and its precision.

## Added

### new:streaming-limiter
For valid inputs the streaming limiter MUST emit the same stereo frames in the same order and report the same maximum reduction as LimitTruePeak, independently of input block boundaries. It MUST process with bounded working storage and emit audio before more than two seconds of input accumulate, without requiring the caller to retain consumed input. A failure from the output consumer MUST stop processing and reach the caller.

## Modified

## Removed

## Decisions

## Notes

The caller will process a PCM spool in small blocks. Include uneven block divisions, a peak near a block boundary, intersample limiting, and a below-ceiling case. Test bounded delay by observing actual output while feeding the stream. Keep the existing limiter contracts including transparency below the ceiling. Share processing between both APIs. Cue needs a fast path for common programs under its existing script deadline.
