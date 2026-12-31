---
module: audio
phase: applied
run: 20261230T223617-744df620e2e000e8cd946b15
---

## Motivation

Checking a 37-minute program took at least 175 seconds, and the director had to look at CPU use to tell whether Cue was still working. In a profile of a two-minute program check, 87% of the time went to one measurement, the true peak in the final loudness report. Every check and render makes that report, so each small change to a mix costs minutes.

## Interface

`LoudnessMeter` keeps its methods and its results.

## Added

### AUD-024
For speech-like stereo audio whose level varies, `LoudnessMeter` MUST take no more than eight times as long as `LoudnessTrialMeter` takes for the same frames, with the trial's ceiling set to the audio's true peak.

### AUD-025
The reported true peak MUST be the highest of all samples and all interpolated points between them, wherever it falls. This includes a peak between two samples that are both lower than an earlier peak, a peak in only one channel, one that crosses a block boundary and one in the last gap. Reading `Result` part way through and then adding more audio gives the same final result as reading it once.

## Modified

## Removed

## Decisions

- faster-peak-report: The time limit is relative to the trial meter, so it doesn't depend on the speed of the computer. The measured ratio was about 30 before the change and between 1 and 2 with a prototype.

## Notes

From issues #56 and #59. It doesn't add the progress output or the profile that they ask for. Measure again after this change before deciding whether progress output is still needed.

`peakMeter` in `internal/loudness/peak.go` interpolates seven points in every gap between samples, with 96 weights for each. A program check runs it twice for every frame, once for the program and once for the chapter. At the speed measured below, that comes to about 175 seconds for 37 minutes of audio, which matches the report. `trialPeakMeter` in `trial.go` already skips a group of gaps when `truepeak.BelowCeiling` shows that it can't pass the ceiling. The same test with the highest peak so far as the ceiling skips most of the work and can't change the maximum.

With a prototype, 60 seconds of varying synthetic speech took 0.23 seconds instead of 2.4, with the same true peak. After 5 dB of limiting, when many peaks sit close to the ceiling, it took 0.67. A steady tone gains least, because every period is as high as the last. A two-minute program of steady tones gave an identical manifest, and the existing audio and cue evals passed.

For the time limit, compare the fastest of several runs of each meter in the same process.

Offline `fireweed verify faster-peak-report` accepted the fail-first evidence from the combined AUD-024 and AUD-025 eval. The fastest of three full reports took 226.76 ms and the fastest trial took 7.08 ms, a ratio of 32.02 against the required maximum of 8. Only the timing assertion failed. The timed reports measured the independently calculated right-channel peak across the block boundary, and the trial accepted that exact ceiling.

Both focused AUD-025 evals passed on the baseline. They cover the larger intersample peak in either channel when both adjacent samples are smaller than the earlier peak, a split across that gap, and revising a zero-padded final gap on further input. The writable implementation files are `packages/audio/internal/loudness/peak.go` and `packages/audio/internal/loudness/meter.go`.

The report now bounds groups of 128 gaps against the running peak with `truepeak.BelowCeiling`. It measures each gap in a group when the bound cannot rule out a larger peak. `Result` measures the pending gaps on a zero-padded copy so later blocks can replace that padding.

Offline `fireweed verify --quick` passed after implementation. Three runs of the AUD-024 fixture with timing logs measured 19.00–21.95 ms for the full report and 7.32–7.52 ms for the trial, with per-run ratios of 2.60–2.94 against the maximum of 8. A temporary comparison against the original exhaustive meter matched exactly across irregular blocks and repeated prefix reads for silence, varied levels, and samples at extreme float64 magnitudes.

## Provenance

- evals 2026-12-30T22:41:13.572224607Z agent=codex-gpt-6-2-sol-high delivery=host fireweed=0.3.2 playbook=8166530e0229b7590dd653f9fa89410297de4d1dc86a99a4be123a7c6c8208a6 tests=146 failing=1 passing=145
- audit 2026-12-30T22:41:51.94830836Z agent=codex-gpt-6-3-astra-high delivery=host fireweed=0.3.2 playbook=d07165ee60a1dfc33c7fb7539847425d0d782bf03907a858ad0efd72bb5ac5e3 tests=0 failing=0 passing=0
- impl 2026-12-30T22:46:55.620810337Z agent=codex-gpt-6-2-sol-high delivery=host fireweed=0.3.2 playbook=207a5c2f00b27912675d61410b96197c1266336521f13d85cf071b47c901ffad tests=1842 failing=0 passing=1842

## Audit

No findings; checked AUD-024, AUD-025
