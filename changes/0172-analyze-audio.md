---
module: mix
---

## Motivation

Agents look for quiet places to cut, the strikes of a bell or a repeated sound before they listen. These are measurements on audio values, so they belong next to them.

## Interface

Functions over a value and an optional range return levels, quiet spans, sustained tones, sharp attacks and places that resemble a sample. Every result is in frames of the value that was passed in.

## Added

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

- Measure RMS on the equal-weight mono mix of the original source frames, linear relative to full scale.

- - signal-analysis: Quiet and attack estimates use 10 ms RMS blocks from the louder channel, with quiet below −50 dBFS. An attack candidate rises by at least 12 dB over the preceding 30 ms, reaches at least −40 dBFS, and is grouped with candidates within 60 ms of its onset.

- - signal-analysis: Tone estimates use the louder channel in each approximately 40 ms Hann-windowed spectrum. A tone needs at least 75 percent of the spectral energy near the dominant peak and consistent pitch over approximately 80 ms.

- - listening-windows: Event candidates use audible runs with gaps of up to 30 ms bridged. Ending candidates bridge up to 150 ms between active blocks, show up to 450 ms of the end of each sustained run, and retain the final run even if it is brief.

- - listening-windows: Sound search ranks absolute normalized waveform correlations in the target sample clock, using the stronger sample channel and the best correlation across target channels. It offers scores of at least 0.35, marks scores below 0.80 and constant templates uncertain, and suppresses lower-scoring peaks within half the sample length or 1 ms, whichever is longer.

## Notes

Copy from `analysis*.go`, `listening_spans.go` and `sound_search.go` in `packages/cue/internal/media`.
