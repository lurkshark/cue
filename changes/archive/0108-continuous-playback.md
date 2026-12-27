---
module: cue
phase: applied
run: 20261227T091508-20b7135556e17dc60739df1a
---

## Motivation

A director following listen continuations hears clicks that are absent from a continuous audition. Budget boundaries and the duration cap should have no sound of their own.

## Interface

Keep cue listen's compact and stereo playback, byte budgets, source coordinates, continuation arguments and playback handle behavior. The original requested interval governs the conversion across pages.

## Added

### CUE-250
For compact and stereo listen playback, concatenating the decoded audio from successive next_args pages MUST give the same samples and frame count as converting the requested interval once, including splits at the byte budget or duration cap and nonintegral sample-rate ratios. Each page MUST still respect its byte budget.

## Modified

## Removed

## Decisions

## Notes

Use offline PCM fixtures through the public interface. Compare a 48 kHz mono 1 s cosine at 10 kHz with amplitude 16000, using a 9000-byte budget and a single larger page. Cover stereo conversion, a noninteger ratio, a duration split and a nonzero requested start. Check continuations terminate and playback handles still export the right interval. Preserve original channel decisions, filter context and cumulative sample clock across pages with bounded reads. Avoid buffering a whole long source. Retain compatibility with existing listen arguments and unrelated queued work.

Fail-first evidence from `CGO_ENABLED=0 go test ./packages/cue/evals -run '^Test_CUE_250_' -count=1 -v`. The compact 9000-byte pages first differ at output frame 3090. Budgeted stereo at 44.1 kHz returns 23,143 frames versus 23,136 in one page and changes samples. The compact duration split selects `left` on its first page where the full interval calls for `average`. The stereo duration split changes samples near the seam, and exporting the continuation tail by handle in a fresh process returns 630 for the first left sample instead of 460.

Existing listening, handle and resampling evals passed with `CGO_ENABLED=0 go test ./packages/cue/evals -run '^Test_CUE_(02[3-7]|23[4-6])_' -count=1`.

The implementation-writable files for the missing behavior are `packages/cue/internal/media/listen.go` for conversion, `packages/cue/internal/entry/listen.go` for paging and budgets, and `packages/cue/internal/entry/playback_handles.go` for handle replay. No stub was needed.

Listen continuations carry the original start when a byte cut changes the positional start. Compact mix selection scans the requested interval during validation, while conversion retains a page and its filter context. Handle receipts record the original conversion interval so a later process can export the same samples.

Passed `CGO_ENABLED=0 go test ./packages/cue/evals -run '^Test_CUE_(250|02[3-7]|23[2-6])_' -count=1` using a writable Go build cache.

An offline 11,027 Hz PCM fixture with a 137 ms start produced the same 377,428 stereo frames across three duration-capped pages and 39 pages under a 53,000-byte budget. Full `fireweed verify continuous-playback` passed.
## Audit

No findings; checked CUE-250
## Provenance

- evals 2026-12-27T09:21:20.955827Z agent=sh fireweed=0.3.1 playbook=5e05bacdae954379b468564c11429c5532016e26a7afbcd418f9bdb9441e151c tests=1582 failing=7 passing=1575
- audit 2026-12-27T09:21:41.499798Z agent=sh fireweed=0.3.1 playbook=af82dfbbb21a41a13c693f48de95ff7540e3b1a20f18c8f6a1a65e0106b7dc96 tests=0 failing=0 passing=0
- impl 2026-12-27T09:34:03.713102Z agent=sh fireweed=0.3.1 playbook=5f856d6bcab308b9ff1a8a7c03b9d2547744112aba81dd30dea8f61ec8062b03 tests=1582 failing=0 passing=1582

