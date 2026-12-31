---
module: mix
---

## Motivation

Delivery sets one gain for the whole program and limits peaks where that is needed. It has to give the same result in a check, a render and a script, and it must not hold an hour of audio in memory. Agents also measure a recording to look for quiet places to cut, the strikes of a bell or a repeated sound before they listen. Both are measurements on audio values, so they belong next to them.

## Interface

`Master` takes a value, a loudness target and a true peak ceiling and returns a value with its measurements. `Measure` returns loudness, true peak and sample peak for a value or for several ranges of it. Both report progress to the caller and stop when canceled.

Functions over a value and an optional range return levels, quiet spans, sustained tones, sharp attacks and places that resemble a sample. Every result is in frames of the value that was passed in.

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

### new:levels-and-quiet
Levels and quiet spans MUST describe exactly the requested range, with positions counted from the start of the whole value. A silent range gives finite numbers or no value.

### new:tones-and-attacks
Sustained tones MUST be listed in time order with their frequency within 3 percent, range and strength, and attacks with their time and rise. One ringing strike is one attack. Silence has neither.

### new:similar-sounds
Searching for a sample MUST find its repetitions at other levels, rank them by score, join peaks that belong to one hit and mark weak matches as uncertain. A silent sample fails.

### new:covering-windows
Splitting a value into windows MUST cover every frame, including the last, with the given length and overlap.

### new:analysis-cost
Analyzing a range MUST decode only that range and its margin.

## Modified

## Removed

## Decisions

- Targets run from -40 to -5 LUFS and ceilings from -9 to 0 dBTP.

- The master loudness report retains extra true peak precision when rounding to tenths would display a compliant measurement above a fractional ceiling.

- Measure RMS on the equal-weight mono mix of the original source frames, linear relative to full scale.

- Quiet and attack estimates use 10 ms RMS blocks from the louder channel, with quiet below −50 dBFS. An attack candidate rises by at least 12 dB over the preceding 30 ms, reaches at least −40 dBFS, and is grouped with candidates within 60 ms of its onset.

- Tone estimates use the louder channel in each approximately 40 ms Hann-windowed spectrum. A tone needs at least 75 percent of the spectral energy near the dominant peak and consistent pitch over approximately 80 ms.

- Event candidates use audible runs with gaps of up to 30 ms bridged. Ending candidates bridge up to 150 ms between active blocks, show up to 450 ms of the end of each sustained run, and retain the final run even if it is brief.

- Sound search ranks absolute normalized waveform correlations in the target sample clock, using the stronger sample channel and the best correlation across target channels. It offers scores of at least 0.35, marks scores below 0.80 and constant templates uncertain, and suppresses lower-scoring peaks within half the sample length or 1 ms, whichever is longer.

## Notes

Copy from `program_master.go`, `program_loudness.go` in `packages/cue/internal/project` and `master.go` in `internal/media`. The loudness meter and limiter stay in `audio`.

Copy from `analysis*.go`, `listening_spans.go` and `sound_search.go` in `packages/cue/internal/media`.

Limiting is slow: one minute of audio with constant peaks took about 1.5 seconds for each pass. For evals of an hour, use quiet audio that needs no limiting. Use at most two minutes of audio to test limiting.
