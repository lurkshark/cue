---
module: cue
set:
    depends_on:
        - audio
---

## Motivation

A reachable program with recurring peaks completes in the CLI but times out during the same hosted audition. The 45-second parity guarantee needs coverage for repeated gain adjustments throughout the program.

## Interface

Keep project.program.master and the CLI loudness contract, default time, scratch and memory limits, target tolerance, reduction limit, digest and delivery behavior. Use the audio trial meter for repeated measurements where useful.

## Added

### new:recurring-peaks
Under default host limits, project.program.master MUST complete a reachable 45-second stereo master with recurring peak reduction and multiple gain trials. Its frame count and digest MUST match render program with the same target. The delivered audio MUST satisfy the requested loudness tolerance and true peak ceiling.

## Modified

## Removed

## Decisions

## Notes

Use loudnessTone(45000, 1000, 0.06) and multiply the already quantized samples in the first 100 ms of every second by four (96 interleaved samples per millisecond). Request −9 LUFS and the default −1 dBTP ceiling. Exercise the real default host deadline through public operations and verify the delivered audio. Allow headroom for CI. Do not raise limits, relax checks or specialize to the fixture. Keep the gain sequence and existing delivery digests stable. Avoid full reports during trial passes, defer any source peak work needed for fallback, and keep cancellation, accounting and block processing intact.
