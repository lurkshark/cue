---
module: audio
---

## Motivation

A director waiting for a master pays for a complete loudness report on every trial gain, even when only integrated loudness and compliance with a peak ceiling are needed. Repeated measurements can exhaust the hosted deadline.

## Interface

Add a streaming trial meter to the audio facade for 48 kHz stereo blocks. It takes an optional finite dBTP ceiling. Its result gives integrated LUFS and a boolean indicating whether the peak exceeds that ceiling. With no ceiling the boolean is false. Keep LoudnessMeter unchanged for full reports.

## Added

### new:loudness-trials
The trial meter MUST return the same integrated loudness, including absence, as LoudnessMeter for the same frames. It MUST report excess exactly when a ceiling and a measured true peak are both present and the peak is strictly above that ceiling. Results MUST be independent of block boundaries.

## Modified

## Removed

## Decisions

## Notes

Test through the audio facade against full measurements, including silence, short input, exact equality, intersample peaks across blocks, final gaps and repeated result reads. Reuse existing gating and interpolation. Keep storage bounded apart from gate history. Skip peak work without a ceiling or after a known excess. For groups safely below the ceiling, a conservative bound on samples including the interpolation halo can avoid expensive convolution. See the limiter's group checks. Retain exact results near the threshold.
