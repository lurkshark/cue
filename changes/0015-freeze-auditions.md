---
module: cue
---

## Motivation

A second director needs the same choices even if the original script or room file disappears. Preserve independent, replayable options with their issue and input identities.

## Interface

Use cue.Run. Keep preview disposable. Frozen choices stay playable across revisions.

## Added

### new:freeze
`cue run --propose FILE [--room WAV]` MUST save the same options as preview without requiring an output directory. Return project, unchanged revision, issue_id, take_sha256, script_sha256, supplied room_sha256 and ordered options including unique id, label, frames, WAV sha256 and clips. Nested next MUST give proposal_ids and point to show issue, which includes those options under options. Invalid recipes MUST return INVALID_RECIPE without saving any options or changing next.

### new:replay
`cue review ID [START END] --out PATH` MUST replay a frozen WAV or exact half-open stereo excerpt (48 kHz, up to ten seconds for ranges) after removing external inputs and after brief changes. Return id, full sha256, start_frame, end_frame and stage audition. Preserve next and raw notes. Use INVALID_RANGE, OUTPUT_EXISTS, UNKNOWN_OPTION and DAMAGED_OPTION respectively for bad bounds, occupied output, absent ID and altered frozen audio. Leave destinations untouched on errors.

### new:evidence
`cue show ID` MUST return option (including clips), issue with cited observation, base_revision, project, take_sha256, script_sha256 and supplied room_sha256 even after a brief change clears proposal_ids from next. Help MUST explain how to propose, recover and hear an ID. Return approval pending on show ID even after playback.

## Modified

## Removed

## Decisions
