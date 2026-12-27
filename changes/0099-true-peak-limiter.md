---
module: audio
---

## Motivation

A director must be able to deliver a program at a chosen loudness. Speech with a few loud peaks can't be raised to a usual podcast level such as -16 LUFS by gain alone, because the peaks pass full scale first. Something has to turn those peaks down briefly without changing the rest.

## Interface

The `audio` package applies a gain and a true peak ceiling to stereo audio at 48 kHz that the caller supplies in order, in blocks of any size. It returns the same number of frames and the largest reduction it made, in dB.

## Added

### new:peak-ceiling
After the requested gain, the true peak of the output MUST be at or below the ceiling, as this package measures it.

### new:same-place
Output MUST have the same frame count as the input, with every sound at its original position.

### new:even-reduction
Both channels MUST receive the same reduction at every frame, so sounds keep their place between left and right.

### new:brief-reduction
More than 500 ms away from any peak above the ceiling, output MUST be within 0.1 dB of the requested gain. If no peak is above the ceiling, the output is exactly the input times the gain.

### new:clean-reduction
A steady 100 Hz tone raised 6 dB above the ceiling MUST come out with less than 1% total harmonic distortion.

### new:reported-reduction
The reported reduction MUST match the largest one applied within 0.1 dB, and is zero when nothing was reduced.

### new:limiter-blocks
Output and the reported reduction MUST NOT depend on how the audio is divided into blocks.

### new:invalid-limit
A gain or ceiling that isn't finite, a ceiling above 0 dB, or a sample that isn't finite MUST return an error.

## Modified

## Removed

## Decisions

## Notes

This change follows the one that adds loudness measurement, and uses the same true peak estimate.

Look ahead a few milliseconds so the reduction starts before the peak. Aim slightly below the ceiling, because the caller rounds to PCM16 afterward.
