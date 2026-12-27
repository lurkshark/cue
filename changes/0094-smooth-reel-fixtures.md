---
module: cue
eval_fix:
    - CUE-047
    - CUE-050
    - CUE-067
---

## Motivation

A later change replaces the way Cue converts sample rates, because the current method adds audible tones to dialogue. Three evals reject any better method. Their test signals jump by hundreds of units between neighboring samples, and they expect the exact numbers that simple averaging or interpolation produces at each jump. CUE-047, CUE-050 and CUE-067 promise labels, order, coverage and source ranges, not those numbers.

## Interface

## Added

## Modified

## Removed

## Decisions

## Notes

These corrections pass with both the current code and a band-limited converter in a scratch copy:

- In `importTermReelTake` and the matching generator in `named_performances_test.go`, use a rising and falling ramp instead of one that drops back to its start. For example, use `step := frame / 3 % 514` and add `min(step, 514-step)`.
- In `assertTermReelPage`, accept a difference of up to 2 from the expected sample.
- In the CUE-050 coverage eval, the last source frame is a single large negative sample. Check that the end of the reel is below half that value, which still fails if the frame is lost.

Keep every assertion about labels, digests, frame ranges and page bounds exact.
