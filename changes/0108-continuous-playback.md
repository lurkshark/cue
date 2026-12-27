---
module: cue
---

## Motivation

A director following listen continuations hears clicks that are absent from a continuous audition. Budget boundaries and the duration cap should have no sound of their own.

## Interface

Keep cue listen's compact and stereo playback, byte budgets, source coordinates, continuation arguments and playback handle behavior. The original requested interval governs the conversion across pages.

## Added

### new:continuous-playback
For compact and stereo listen playback, concatenating the decoded audio from successive next_args pages MUST give the same samples and frame count as converting the requested interval once, including splits at the byte budget or duration cap and nonintegral sample-rate ratios. Each page MUST still respect its byte budget.

## Modified

## Removed

## Decisions

## Notes

Use offline PCM fixtures through the public interface. Compare a 48 kHz mono 1 s cosine at 10 kHz with amplitude 16000, using a 9000-byte budget and a single larger page. Cover stereo conversion, a noninteger ratio, a duration split and a nonzero requested start. Check continuations terminate and playback handles still export the right interval. Preserve original channel decisions, filter context and cumulative sample clock across pages with bounded reads. Avoid buffering a whole long source. Retain compatibility with existing listen arguments and unrelated queued work.
