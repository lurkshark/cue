---
module: audio
---

## Motivation

Dialogue must keep the sound of the original recording when Cue converts it to the 48 kHz working format. The current conversion draws straight lines between samples. In a 24 kHz recording, an 8 kHz tone loses 2.5 dB and gains a false tone at 16 kHz only 12 dB below the original level. That dulls voices and adds a metallic edge to "s" sounds.

SYSTEM.md allows further modules. Sample-rate conversion has a small interface and needs no project, catalog or command, so it starts the `audio` module.

## Interface

The `audio` package converts one channel between two sample rates. The caller gives the source rate, the output rate, the source frame count and the range of output frames it wants, and supplies source samples by frame position. Samples are floating point. The package reads no files and keeps no state between calls that changes a result.

## Added

### new:output-clock
Converting F frames from rate A to rate B MUST produce F x B / A frames, rounded up. Output frame k represents the source at time k / B, so a sound keeps its position.

### new:kept-band
Tones up to 90% of half the lower rate MUST keep their level within 0.5 dB.

### new:rejected-band
When converting to a higher rate, false tones from a tone up to 90% of half the source rate MUST be at least 80 dB below it. When converting to a lower rate, a tone at least 10% above half the output rate MUST come out at least 80 dB below its original level.

### new:any-range
Any requested output range MUST equal the same frames of the full conversion exactly, whatever ranges were requested before.

### new:held-edges
The signal before the first source frame and after the last MUST be treated as holding that frame's value. A constant signal stays constant to both ends.

### new:equal-rates
When the two rates are equal, output samples MUST equal the source samples exactly.

### new:invalid-conversion
A rate or frame count that isn't positive, or a range outside the output, MUST return an error and no samples.

## Modified

## Removed

## Decisions

## Notes

A scratch version met these limits with a windowed sinc filter: 32 zero crossings on each side, a Kaiser window with beta 10 and a cutoff at 96% of half the lower rate. It lost 0.16 dB at 90%, and rejected tones 10% above the limit by more than 110 dB.

Speed matters, because one caller runs inside a 5-second script limit. A plain loop over a precomputed 68-value filter converted five minutes of one channel from 24 to 48 kHz in 0.23 s. A version that made a function call for every sample added about 8 s to a five-minute stereo scene. Let the caller supply samples in blocks.

Unusual rates such as 47,999 Hz need a different filter for almost every output frame. Limit the memory used for filters by interpolating between a fixed number of them.
