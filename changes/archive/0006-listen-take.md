---
module: cue
phase: applied
run: 20261222T033338-9eb705a7783d26d93b41bc20
---

## Motivation

Let the director hear the exact recorded passage after the external WAV moves. Keep playback separate from listening evidence (design section 7).

## Interface

Use cue.Run after saving a scene. Support one external take in the probe PCM format. FRAME and END are nonnegative decimal source frames, with END exclusive. Return audio through a local WAV handle for the caller's listening bridge.

## Added

### CUE-019
`cue import take PATH` MUST store the caller-relative recording independently, returning exit 0, project, new revision, ref take:performance, origin external and all probe fields. Before listening notes, next MUST return stage review with current project, revision, ref, sha256, scene_id, ordered cue_ids, coverage unknown and next_args ["review","take:performance","0","END","--out","PATH"] with END replaced by the decimal frame count capped at ten seconds.

### CUE-020
`cue review take:performance FRAME END --out PATH` MUST create a new caller-relative WAV with exactly the requested source frames at original rate and channels, surviving replacement of the import input. Return exit 0, project, revision, source sha256, ref, stage raw, nonempty label, start_frame, end_frame, path and, if more remains, next_args continuing at END for up to ten seconds. Retrieval MUST leave next unchanged.

### CUE-021
Missing and malformed imports MUST use probe errors. Empty recordings return INVALID_AUDIO and replacing a saved take returns TAKE_EXISTS. Empty, reversed, nonnumeric, negative, past-end or over-ten-second ranges MUST return INVALID_RANGE without creating output. Existing output returns OUTPUT_EXISTS without overwrite. All failures return nonzero with error.code and preserve next and any stored take.

## Modified

## Removed

## Decisions
## Provenance

- evals 2026-12-22T03:34:14.174464Z agent=manual fireweed=0.3.1 playbook=5e05bacdae954379b468564c11429c5532016e26a7afbcd418f9bdb9441e151c tests=21 failing=3 passing=18
- audit 2026-12-22T03:34:21.542716Z agent=manual fireweed=0.3.1 playbook=af82dfbbb21a41a13c693f48de95ff7540e3b1a20f18c8f6a1a65e0106b7dc96 tests=0 failing=0 passing=0
- impl 2026-12-22T03:35:17.299297Z agent=manual fireweed=0.3.1 playbook=5f856d6bcab308b9ff1a8a7c03b9d2547744112aba81dd30dea8f61ec8062b03 tests=21 failing=0 passing=21

## Audit

No findings; checked CUE-019, CUE-020, CUE-021
