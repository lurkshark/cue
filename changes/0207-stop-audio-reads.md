---
module: mix
fixes:
  - MIX-008
---

## Motivation

An agent that cancels a slow measurement, or whose script runs out of time, expects the work to stop. Today only mastering and loudness measurement can be stopped. Analysis, sample search and plain reads continue to the end, and generated silence isn't counted by any budget because nothing is decoded.

## Interface

`ReadOptions` gains a `Context`, and `WorkOptions` uses that one in place of its own. Every function that reads audio takes it: `Analyze`, `SearchSound`, `SpeechIntervals`, `ReadMix`, `Stems`, `WriteWAV`, `WriteListeningWAV`, `Check`, `Measure` and `Master`. `Stems` and any other operation with its own options type pass it through. A nil `Context` never cancels.

A value can use another value as input many times. When a read would need more working memory than the package allows, it returns an error that matches `mix.ErrTooComplex`.

## Added

### new:cancel-audio-reads
Every operation that reads audio MUST stop within a second of being canceled and return the cancellation. This includes generated silence, repeated material and work after decoding.

### new:bound-audio-reuse
A read that can't stay below 64 MiB, for instance because a value was mixed with itself many times, MUST fail before it produces a sample, with an error the caller can recognize. Finding this out never takes more than a second.

## Modified

## Removed

## Decisions

- @spec(new:cancel-audio-reads) Cancellation is part of the read options, so an operation added later can be stopped in the same way.

## Notes

`analyzeSignal` in `packages/mix/internal/playback/analysis.go` and the scan in `sound_search.go` loop without checking anything. `BeforeDecode` is called only for source frames, so a value made of silence never reaches it.

At `395386e`, analyzing a very long `Silence` ran for 35 seconds. The size of the work doubles with each step that places a value on itself with `Mix`, and 18 to 30 steps are enough to use far more than the 64 MiB that MIX-008 allows. Creating such a value is cheap and stays allowed by MIX-010.

Update the callers in `packages/cue` for the moved field without changing their behavior. The script limits in Cue are a separate change.
