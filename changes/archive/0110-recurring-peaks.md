---
module: cue
phase: applied
run: 20261227T094917-0ab4bb757119f341ed257922
set:
    depends_on:
        - audio
---

## Motivation

A reachable program with recurring peaks completes in the CLI but times out during the same hosted audition. The 45-second parity guarantee needs coverage for repeated gain adjustments throughout the program.

## Interface

Keep project.program.master and the CLI loudness contract, default time, scratch and memory limits, target tolerance, reduction limit, digest and delivery behavior. Use the audio trial meter for repeated measurements where useful.

## Added

### CUE-251
Under default host limits, project.program.master MUST complete a reachable 45-second stereo master with recurring peak reduction and multiple gain trials. Its frame count and digest MUST match render program with the same target. The delivered audio MUST satisfy the requested loudness tolerance and true peak ceiling.

## Modified

## Removed

## Decisions

## Notes

Use loudnessTone(45000, 1000, 0.06) and multiply the already quantized samples in the first 100 ms of every second by four (96 interleaved samples per millisecond). Request −9 LUFS and the default −1 dBTP ceiling. Exercise the real default host deadline through public operations and verify the delivered audio. Allow headroom for CI. Do not raise limits, relax checks or specialize to the fixture. Keep the gain sequence and existing delivery digests stable. Avoid full reports during trial passes, defer any source peak work needed for fallback, and keep cancellation, accounting and block processing intact.

CUE-251 fail-first evidence from `go test ./packages/cue/evals -run '^Test_CUE_251_' -count=1 -v`. The CLI produced an export with 2,160,000 stereo frames, a matching WAV digest, positive peak reduction, and measured loudness and true peak within the requested limits. The hosted call returned `LIMIT_EXCEEDED` for `time_ms` at `Program.master` with the default limits. The eval also compares the hosted master digest and frame count with the CLI and replays a window around the final peak once hosted mastering succeeds.

The existing CUE-247 eval passed under the same test environment, including hosted peak reduction and the lowered-scratch rollback case.

The implementation phase can address this in `packages/cue/internal/project/program_loudness.go` using the audio trial meter. The existing public entry points were sufficient for the eval.

Full `fireweed verify recurring-peaks` passed all 1,583 Cue cases, including CUE-247 and CUE-251. A timed local run completed the hosted operation in 2.86 seconds under the default five-second deadline. Its 2,160,000-frame master matched the pre-change CLI WAV digest and independently measured −9.272337 LUFS and −1.008781 dBTP.

## Provenance

- evals 2026-12-27T09:54:25.850855Z agent=sh fireweed=0.3.1 playbook=5e05bacdae954379b468564c11429c5532016e26a7afbcd418f9bdb9441e151c tests=1583 failing=1 passing=1582
- audit 2026-12-27T09:54:56.031716Z agent=sh fireweed=0.3.1 playbook=af82dfbbb21a41a13c693f48de95ff7540e3b1a20f18c8f6a1a65e0106b7dc96 tests=0 failing=0 passing=0
- impl 2026-12-27T10:07:27.163565Z agent=sh fireweed=0.3.1 playbook=5f856d6bcab308b9ff1a8a7c03b9d2547744112aba81dd30dea8f61ec8062b03 tests=1583 failing=0 passing=1583

## Audit

No findings; checked CUE-251
