---
module: cue
---

## Motivation

A recurring sound has to be compared across every place it occurs, including copies that a model baked into a performance.

## Interface

`review.occurrences(program_audio, sound, include_embedded=False)` returns the places a sound occurs. Each has the scene, positions in the scene and the program, the method, a score and `excerpt(before_ms=, after_ms=, tail=)`. The built-in recipe `@builtin/compare-sound --arg sound=ID` plays them.

## Added

### new:was-cue-132
Every placement of the sound MUST be found at its exact position, in the scene and in the program, with its treatment. This works on a stored render and on staged work.

### new:was-cue-134
With `include_embedded=True`, places that only resemble the sound MUST be added in time order and marked as approximate with their score. A match inside a known placement or its tail isn't listed twice.

## Modified

## Removed

## Decisions

## Notes
