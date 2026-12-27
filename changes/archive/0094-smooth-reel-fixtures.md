---
eval_fix:
    - CUE-047
    - CUE-050
    - CUE-067
module: cue
phase: applied
run: 20261227T044049-28501752c1d39468f59b64ca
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

Verification passed on the current implementation with `CGO_ENABLED=0` and provider credentials unset. The Fireweed eval hook reported 1,489 passing results, including all 11 top-level tests for CUE-047, CUE-050 and CUE-067.

Implementation phase verification passed with `fireweed verify smooth-reel-fixtures`, `CGO_ENABLED=0`, and provider credentials unset. The eval phase had already made all three corrections, so no implementation edits were needed. The boundary check reported case-count warnings for six unrelated specs.

## Provenance

- evals 2026-12-27T04:45:57.460197Z agent=sh fireweed=0.3.1 playbook=5e05bacdae954379b468564c11429c5532016e26a7afbcd418f9bdb9441e151c tests=1489 failing=0 passing=1489
- audit 2026-12-27T04:46:42.145971Z agent=sh fireweed=0.3.1 playbook=af82dfbbb21a41a13c693f48de95ff7540e3b1a20f18c8f6a1a65e0106b7dc96 tests=0 failing=0 passing=0
- impl 2026-12-27T04:48:56.018529Z agent=sh fireweed=0.3.1 playbook=5f856d6bcab308b9ff1a8a7c03b9d2547744112aba81dd30dea8f61ec8062b03 tests=1489 failing=0 passing=1489

## Audit

No findings; checked CUE-047, CUE-050, CUE-067
