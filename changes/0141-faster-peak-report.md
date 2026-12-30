---
module: audio
---

## Motivation

Checking a 37-minute program took at least 175 seconds, and the director had to look at CPU use to tell whether Cue was still working. In a profile of a two-minute program check, 87% of the time went to one measurement, the true peak in the final loudness report. Every check and render makes that report, so each small change to a mix costs minutes.

## Interface

`LoudnessMeter` keeps its methods and its results.

## Added

### new:quick-true-peak
For speech-like stereo audio whose level varies, `LoudnessMeter` MUST take no more than eight times as long as `LoudnessTrialMeter` takes for the same frames, with the trial's ceiling set to the audio's true peak.

### new:exact-true-peak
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
