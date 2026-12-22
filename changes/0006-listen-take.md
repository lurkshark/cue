---
module: cue
---

## Motivation

Let the director hear the exact recorded passage after the external WAV moves. Keep playback separate from listening evidence (design section 7).

## Interface

Use cue.Run after saving a scene. Support one external take in the probe PCM format. FRAME and END are nonnegative decimal source frames, with END exclusive. Return audio through a local WAV handle for the caller's listening bridge.

## Added

### new:take
`cue import take PATH` MUST store the caller-relative recording independently, returning exit 0, project, new revision, ref take:performance, origin external and all probe fields. Before listening notes, next MUST return stage review with current project, revision, ref, sha256, scene_id, ordered cue_ids, coverage unknown and next_args ["review","take:performance","0","END","--out","PATH"] with END replaced by the decimal frame count capped at ten seconds.

### new:excerpt
`cue review take:performance FRAME END --out PATH` MUST create a new caller-relative WAV with exactly the requested source frames at original rate and channels, surviving replacement of the import input. Return exit 0, project, revision, source sha256, ref, stage raw, nonempty label, start_frame, end_frame, path and, if more remains, next_args continuing at END for up to ten seconds. Retrieval MUST leave next unchanged.

### new:listen-errors
Missing and malformed imports MUST use probe errors. Empty recordings return INVALID_AUDIO and replacing a saved take returns TAKE_EXISTS. Empty, reversed, nonnumeric, negative, past-end or over-ten-second ranges MUST return INVALID_RANGE without creating output. Existing output returns OUTPUT_EXISTS without overwrite. All failures return nonzero with error.code and preserve next and any stored take.

## Modified

## Removed

## Decisions
