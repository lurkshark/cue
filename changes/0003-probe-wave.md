---
module: cue
---

## Motivation

Before hearing a performance the director needs its duration and channel count. Frame counts distinguish the end of a recording from a rounded time. This is the first media check for the offline listening milestone.

## Interface

Use cue.Run with `probe FILE`. Return one JSON object on stdout. Cover little-endian RIFF WAVE with signed 16-bit PCM, mono or stereo. Other encodings and audio editing can follow separately.

## Added

### new:inspect-wave
For a supported WAV, `cue probe FILE` MUST succeed with exit 0, numeric fields `sample_rate_hz`, `channels`, `frames` (per channel), `duration_ms` (rounded upward to the next integer when fractional) and `sha256` containing the lowercase SHA-256 hex digest of the entire file. Skip ancillary RIFF chunks using their declared lengths and odd-length padding. The result MUST omit sample arrays and encoded audio.

### new:independent-probe
Probe MUST resolve relative FILE from the caller, work outside a project and inside one with malformed project metadata, and leave the input bytes and directory contents unchanged.

### new:invalid-wave
For a truncated data chunk, a partial final frame or non-WAVE bytes, probe MUST return nonzero with `error.code` equal to `INVALID_AUDIO` and no frame count. A missing file MUST instead return nonzero with `error.code` equal to `AUDIO_NOT_FOUND`.

## Modified

## Removed

## Decisions
