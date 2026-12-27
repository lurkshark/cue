---
module: cue
phase: applied
run: 20261227T090137-63141d0cd52b56a1a35b53e4
---

## Motivation

A single chapter can appear to exceed the requested true peak ceiling even when the same audio passes in the master report. This makes the delivery report misleading.

## Interface

Apply the master report's precision rule to chapter true peaks in program checks and renders. Preserve ordinary rounding and absent measurements.

## Added

### CUE-249
When rounding to tenths would place a compliant chapter true peak above the requested ceiling, program checks and render manifests MUST report enough precision to show the measured peak is within the ceiling. A chapter spanning the entire master MUST report the same true peak as the master.

## Modified

## Removed

## Decisions

## Notes

Exercise a fractional ceiling with a one-second 48 kHz stereo 1 kHz tone at 0.06 amplitude, multiplying the first 100 ms by four after PCM16 quantization. Try −11 LUFS and −1.04 dBTP. Verify both reports, the underlying measurement and ordinary rounding. Share the precision rule. Do not clamp actual measurements to the ceiling.

The fail-first run of `go test ./packages/cue/evals -run '^Test_CUE_249_' -count=1 -v` with CGO disabled reproduced the mismatch for both a full-master chapter and a chapter in a two-chapter program. Both check and render reported −1 dBTP for the chapter. The exported PCM measured −1.048767363 dBTP against the −1.04 dBTP ceiling, and the single-chapter master reported the measured value. The ordinary-rounding and absent true peak case passed, as did the existing CUE-237 through CUE-243 evals.

The chapter and master report paths are both in the implementation-writable `packages/cue/internal/project/program_loudness.go`.

Implementation verification passed with CGO disabled. The CUE-249 eval confirmed that check and render report enough chapter true peak precision to show compliance with a fractional ceiling, that a full-length chapter matches the master, and that ordinary rounding and absent measurements are preserved. The existing loudness report and target evals passed, as did `fireweed verify chapter-peak-precision`.

## Provenance

- evals 2026-12-27T09:07:35.716776Z agent=sh fireweed=0.3.1 playbook=5e05bacdae954379b468564c11429c5532016e26a7afbcd418f9bdb9441e151c tests=1575 failing=3 passing=1572
- audit 2026-12-27T09:08:02.196803Z agent=sh fireweed=0.3.1 playbook=af82dfbbb21a41a13c693f48de95ff7540e3b1a20f18c8f6a1a65e0106b7dc96 tests=0 failing=0 passing=0
- impl 2026-12-27T09:15:07.583949Z agent=sh fireweed=0.3.1 playbook=5f856d6bcab308b9ff1a8a7c03b9d2547744112aba81dd30dea8f61ec8062b03 tests=1575 failing=0 passing=1575

## Audit

No findings; checked CUE-249
