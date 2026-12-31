---
module: mix
---

## Motivation

Delivery sets one gain for the whole program and limits peaks where that is needed. It has to give the same result in a check, a render and a script, and it must not hold an hour of audio in memory.

## Interface

`Master` takes a value, a loudness target and a true peak ceiling and returns a value with its measurements. `Measure` returns loudness, true peak and sample peak for a value or for several ranges of it. Both report progress to the caller and stop when canceled.

## Added

### new:loudness-target
A mastered value MUST measure within 0.5 LU of the target and at or below the true peak ceiling. One gain applies to the whole value, so its balance stays the same except where a peak is reduced.

### new:unreachable-target
If the target needs more than 6 dB of peak reduction, or the audio is too short or quiet to measure, mastering MUST fail with the loudest target that would work, or say that it can't be measured.

### new:same-master
The same input and settings MUST give identical samples in every process, whether the value is read whole or in ranges.

### new:range-measurements
Measurements of a range MUST describe that part of the finished audio. A range that covers everything has the same values as the whole. A rounded true peak never appears to exceed a ceiling that the audio meets.

### new:long-programs
Measuring or mastering an hour of stereo MUST use less than 128 MiB, report progress at least once for each minute of audio, and stop within a second of being canceled.

## Modified

## Removed

## Decisions

- Targets run from -40 to -5 LUFS and ceilings from -9 to 0 dBTP.

- - loudness-target: The master loudness report retains extra true peak precision when rounding to tenths would display a compliant measurement above a fractional ceiling.

## Notes

Copy from `program_master.go`, `program_loudness.go` in `packages/cue/internal/project` and `master.go` in `internal/media`. The loudness meter and limiter stay in `audio`.
