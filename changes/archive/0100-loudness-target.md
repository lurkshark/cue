---
module: cue
phase: applied
run: 20261227T061525-25cc99cea47d08db53ea433f
set:
    depends_on:
        - audio
---

## Motivation

The design promises a master with explicit loudness, peak and format settings. Today `cue render program` offers only gain and a sample peak limit. A program at -21 LUFS with normal speech peaks can't reach -16 LUFS: the render stops with `MIX_OVERLOAD`, and the director has to finish the master in another tool.

## Interface

`cue render program --loudness LUFS [--true-peak DBTP]` masters to a loudness target. The true peak ceiling defaults to -1. The hosted `project.program.master` settings accept the same values as `loudness_lufs` and `true_peak_dbtp`. There is no default target: without `--loudness`, mastering works as it does now.

The manifest and delivery settings record the target, the ceiling, the gain Cue chose in `gain_db` and the largest peak reduction in `max_reduction_db`. `LOUDNESS_UNREACHABLE` is a new error code.

## Added

### CUE-240
With a loudness target, the master MUST measure within 0.5 LU of the target and at or below the true peak ceiling, as its own `loudness` report shows. One gain applies to the whole program, so the balance between scenes stays the same except where a peak is reduced.

### CUE-241
If the target needs more than 6 dB of peak reduction, or the program is too short or quiet to measure, Cue MUST return `LOUDNESS_UNREACHABLE` and create no render. The message MUST state the loudest target that would work, or that the program can't be measured.

### CUE-242
Combining a loudness target with a gain or sample peak limit, giving a true peak without a target, a target outside -40 to -5, or a ceiling outside -9 to 0 MUST return `INVALID_MASTER_PROFILE`.

### CUE-243
The same inputs and target MUST give identical audio in a fresh process, in a script and in a cold check. Publishing records the target, and a different target is a different delivery.

## Modified

## Removed

## Decisions

The master loudness report retains extra true peak precision when rounding to tenths would display a compliant measurement above a fractional ceiling.

## Notes

Needs the changes that add the limiter to the `audio` module and the loudness report to program renders.

CUE-139 still applies. The gain and any reduction are reported, so nothing is normalized without the director asking.

Reducing peaks also lowers loudness slightly. Measure, choose a gain, limit, measure again and adjust until the result is within tolerance. Stop after a fixed number of passes so the result is repeatable.

Matching the loudness of one scene to another isn't part of this change. The per-chapter report shows where it is needed, and scene gain can already correct it.

Fail-first verification used `CGO_ENABLED=0 go test ./packages/cue/evals -run 'Test_CUE_(240|241|242|243)_' -count=1 -v`. All four evals compiled and reached the command boundary. CUE-240 and CUE-243 received `USAGE` when rendering with `--loudness`. CUE-241 received `USAGE` in the CLI and `INVALID_MASTER_PROFILE` in scripts instead of `LOUDNESS_UNREACHABLE`. CUE-242 received `USAGE` for conflicting and out-of-range CLI settings instead of `INVALID_MASTER_PROFILE`. Existing cue evals for CUE-139, CUE-140, CUE-211, and CUE-237 through CUE-239 passed, as did the audio module evals.

Implementation-writable entry points are `packages/cue/internal/project/program_master.go`, `program_artifact.go`, and `program_loudness.go` for CUE-240 and CUE-241. CLI parsing and diagnostics can use `packages/cue/internal/entry/program.go`, `run.go`, and `hosted.go`. Script profile parsing can use `packages/cue/internal/hosted/program.go` for CUE-242. CUE-243 can use the shared mastering paths and `packages/cue/internal/project/delivery.go`, `delivery_audit.go`, and `delivery_reproduction.go`. These paths already exist in the disposable zone.

Full `fireweed verify loudness-target` passed with CGO disabled and a writable Go build cache. The focused command-boundary evals passed for CUE-139, CUE-140, CUE-211, and CUE-237 through CUE-243. A built CLI smoke check confirmed matching check and render receipts for fractional settings and the hosted diagnostic for exceeding the peak reduction budget.

## Provenance

- evals 2026-12-27T06:23:10.780279Z agent=sh fireweed=0.3.1 playbook=5e05bacdae954379b468564c11429c5532016e26a7afbcd418f9bdb9441e151c tests=1528 failing=18 passing=1510
- audit 2026-12-27T06:23:36.428622Z agent=sh fireweed=0.3.1 playbook=af82dfbbb21a41a13c693f48de95ff7540e3b1a20f18c8f6a1a65e0106b7dc96 tests=0 failing=0 passing=0
- impl 2026-12-27T06:34:11.99426Z agent=sh fireweed=0.3.1 playbook=5f856d6bcab308b9ff1a8a7c03b9d2547744112aba81dd30dea8f61ec8062b03 tests=1528 failing=0 passing=1528

## Audit

No findings; checked CUE-240, CUE-241, CUE-242, CUE-243
