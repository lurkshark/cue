---
module: cue
phase: applied
run: 20261222T032812-3f29f6774293db69edefc2b4
---

## Motivation

Before hearing a performance the director needs its duration and channel count. Frame counts distinguish the end of a recording from a rounded time. This is the first media check for the offline listening milestone.

## Interface

Use cue.Run with `probe FILE`. Return one JSON object on stdout. Cover little-endian RIFF WAVE with signed 16-bit PCM, mono or stereo. Other encodings and audio editing can follow separately.

## Added

### CUE-009
For a supported WAV, `cue probe FILE` MUST succeed with exit 0, numeric fields `sample_rate_hz`, `channels`, `frames` (per channel), `duration_ms` (rounded upward to the next integer when fractional) and `sha256` containing the lowercase SHA-256 hex digest of the entire file. Skip ancillary RIFF chunks using their declared lengths and odd-length padding. The result MUST omit sample arrays and encoded audio.

### CUE-010
Probe MUST resolve relative FILE from the caller, work outside a project and inside one with malformed project metadata, and leave the input bytes and directory contents unchanged.

### CUE-011
For a truncated data chunk, a partial final frame or non-WAVE bytes, probe MUST return nonzero with `error.code` equal to `INVALID_AUDIO` and no frame count. A missing file MUST instead return nonzero with `error.code` equal to `AUDIO_NOT_FOUND`.

## Modified

## Removed

## Decisions
## Provenance

- evals 2026-12-22T03:28:44.887796Z agent=manual fireweed=0.3.1 playbook=5e05bacdae954379b468564c11429c5532016e26a7afbcd418f9bdb9441e151c tests=11 failing=3 passing=8
- audit 2026-12-22T03:28:53.503254Z agent=manual fireweed=0.3.1 playbook=af82dfbbb21a41a13c693f48de95ff7540e3b1a20f18c8f6a1a65e0106b7dc96 tests=0 failing=0 passing=0
- impl 2026-12-22T03:29:17.754558Z agent=manual fireweed=0.3.1 playbook=5f856d6bcab308b9ff1a8a7c03b9d2547744112aba81dd30dea8f61ec8062b03 tests=11 failing=0 passing=11

## Audit

No findings; checked CUE-009, CUE-010, CUE-011
