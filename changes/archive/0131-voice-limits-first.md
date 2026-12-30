---
module: cue
phase: applied
run: 20261229T235552-8e31c27a21a2cc5938931627
---

## Motivation

A producer can write and cast a scene with four voices, get a quote for it and approve the spending before learning that OpenRouter takes only three. Cue then sends the order, and OpenRouter refuses it. With fal the limit is six, and Cue finds out only at the last step. In a recent production, three scenes got as far as OpenRouter and then had to be rewritten for three voices. The limit depends on the script alone, so Cue can report it while the scene is still easy to split.

## Interface

- `estimate SCENE` and `estimate --script` report a scene with too many speaking voices as blocked.
- A hosted `production.quote` for such a scene has action `blocked`, a reason and no quote.
- `INVALID_WIRE_REFERENCES` messages and hints name the provider in use.

## Added

### CUE-277
When an integrated scene has more speaking voices than its provider accepts, `estimate SCENE` and `production.quote` MUST report the job as `blocked`, issue no quote and leave the job out of the new totals. The reason names the provider, its limit, the number of speaking voices and each voice. `estimate SCENE` does this before any reference is attached.

### CUE-278
`estimate --script` MUST list every such scene in `blocked_scenes` with the same facts, count its job as unknown and withhold the total. Drafts are included.

### CUE-279
The count MUST include each speaking voice once, however many lines it has. The limit is three for Seed on OpenRouter and six for Seed on fal. Layered dialogue has no such limit. Cue never drops, merges or reorders voices to fit.

### CUE-280
The limit MUST NOT hide work that already exists. A job with a matching recording is still reused, and one with an unsettled order is still `pending`. `plan`, `prompts` and `compile` without `--wire` still work for the scene.

### CUE-281
Submitting a quote issued before this check MUST fail with `INVALID_WIRE_REFERENCES`, without a request or a hold. `compile --wire` returns the same error. Its message and hint give the limit of the provider in use and suggest splitting the scene or choosing another strategy.

### CUE-282
The `reference_requirements` text of every built-in integrated strategy MUST state how many speaking voices one scene can have.

## Modified

## Removed

## Decisions

- voice-limits-first: The estimate checks the number of voices only. The length and size of a fal reference are still checked by `compile --wire` and `submit`, which refuse them without a request or a hold.
- voice-limits-first: The limits come from `providers`, so `cue` has no copy of them.

## Notes

Issue #24, and the useful part of #31. Needs `MaxReferences` from the `providers` change.

`EstimateRecordings` and `PrepareRecordingQuote` are in `project/recording_quotes.go`, and `forecastScene` is in `project/script_forecast.go`. Make the check after reuse and pending orders are known. A check in `CompileScene` would break inspection and reuse for scenes recorded elsewhere. When a reference is also missing, give the voice limit as the reason, because attaching the reference would not help.

`ErrWireReferences` in `project/wire_job.go` and its hint in `entry/run.go` mention only fal.

A prototype that also checked reference length in the estimate broke the CUE-202 eval that quotes a reference one frame too short. That is why the estimate checks only the count.
## Provenance

- evals 2026-12-30T00:01:09.502958122Z agent=manual fireweed=0.3.1 playbook=5e05bacdae954379b468564c11429c5532016e26a7afbcd418f9bdb9441e151c tests=1642 failing=6 passing=1636
- audit 2026-12-30T00:01:27.482052586Z agent=manual fireweed=0.3.1 playbook=af82dfbbb21a41a13c693f48de95ff7540e3b1a20f18c8f6a1a65e0106b7dc96 tests=0 failing=0 passing=0
- impl 2026-12-30T00:06:19.932881396Z agent=manual fireweed=0.3.1 playbook=5f856d6bcab308b9ff1a8a7c03b9d2547744112aba81dd30dea8f61ec8062b03 tests=1642 failing=0 passing=1642

## Audit

No findings; checked CUE-277, CUE-278, CUE-279, CUE-280, CUE-281, CUE-282
