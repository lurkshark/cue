---
module: cue
phase: applied
run: 20261222T035922-fd68fdcae48b70901e6452eb
---

## Motivation

An inconsistent WAV header can make a player disagree with the director about timing. Check the declared PCM layout before accepting or storing a take. The director also needs to know when a path is a directory instead of a recording.

## Interface

Exercise cue.Run with probe and import take. Keep the shared PCM reader and excerpt writer independent of project state and command parsing.

## Added

### CUE-029
For 16-bit PCM, a byte rate inconsistent with sample rate and frame width, or a data chunk before the format chunk, MUST fail probe and import take with nonzero exit, error.code INVALID_AUDIO and no frames. Preserve next and allow a corrected import.

### CUE-030
A directory supplied as a recording MUST fail probe and import take with nonzero exit and error.code AUDIO_UNREADABLE, with a hint to choose a file. Preserve next.

## Modified

## Removed

## Decisions
## Provenance

- evals 2026-12-22T03:59:40.166947Z agent=manual fireweed=0.3.1 playbook=5e05bacdae954379b468564c11429c5532016e26a7afbcd418f9bdb9441e151c tests=30 failing=2 passing=28
- audit 2026-12-22T03:59:48.820929Z agent=manual fireweed=0.3.1 playbook=af82dfbbb21a41a13c693f48de95ff7540e3b1a20f18c8f6a1a65e0106b7dc96 tests=0 failing=0 passing=0
- impl 2026-12-22T04:00:37.380341Z agent=manual fireweed=0.3.1 playbook=5f856d6bcab308b9ff1a8a7c03b9d2547744112aba81dd30dea8f61ec8062b03 tests=30 failing=0 passing=30

## Audit

No findings; checked CUE-029, CUE-030
