---
module: cue
---

## Motivation

A lift chime descended instead of rising. A second pair of ears needs more than a general waveform score.

## Interface

cue analyze FILE [START_MS END_MS] [--compare FILE [START_MS END_MS]]; support take refs. Use Point Orra and shifted synthetic signals.

Place a short 1950 Hz tone after 180 seconds in a synthetic stereo WAV. Analyze 180000–180420 ms, checking pitch and absolute range. A bounded query must not require decoding or buffering the entire program.

Use the retained cue.Run or cue.RunWith boundary. See cue-design.md §§ 5, 7.

## Added

### new:signal-analysis-levels
Cue MUST return the actual measured interval, channel and mono peaks, RMS and bounded quiet spans in the source clock. Compare two unequal ranges side by side. On silence return finite values or explicit absence. Reject invalid ranges before analysis. A bounded window late in a long master MUST work independently of whole-file analysis limits and retain absolute timestamps.

### new:signal-analysis-tones
Cue MUST identify dominant sustained tones in time order with frequency, range and concentration, separating the 880 and 440 Hz example within 3 percent. Suppress invented tones on silence. Report sharp attack candidates with time and rise, grouping a single ringing hit. Distinguish candidates from confirmed sound identity.

## Modified

## Removed

## Decisions
