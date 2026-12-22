---
module: cue
phase: applied
run: 20261222T043049-d029560aad86cc4bbedca703
---

## Motivation

A second director needs the same choices even if the original script or room file disappears. Preserve independent, replayable options with their issue and input identities.

## Interface

Use cue.Run. Keep preview disposable. Frozen choices stay playable across revisions.

## Added

### CUE-041
`cue run --propose FILE [--room WAV]` MUST save the same options as preview without requiring an output directory. Return project, unchanged revision, issue_id, take_sha256, script_sha256, supplied room_sha256 and ordered options including unique id, label, frames, WAV sha256 and clips. Nested next MUST give proposal_ids and point to show issue, which includes those options under options. Invalid recipes MUST return INVALID_RECIPE without saving any options or changing next.

### CUE-042
`cue review ID [START END] --out PATH` MUST replay a frozen WAV or exact half-open stereo excerpt (48 kHz, up to ten seconds for ranges) after removing external inputs and after brief changes. Return id, full sha256, start_frame, end_frame and stage audition. Preserve next and raw notes. Use INVALID_RANGE, OUTPUT_EXISTS, UNKNOWN_OPTION and DAMAGED_OPTION respectively for bad bounds, occupied output, absent ID and altered frozen audio. Leave destinations untouched on errors.

### CUE-043
`cue show ID` MUST return option (including clips), issue with cited observation, base_revision, project, take_sha256, script_sha256 and supplied room_sha256 even after a brief change clears proposal_ids from next. Help MUST explain how to propose, recover and hear an ID. Return approval pending on show ID even after playback.

## Modified

## Removed

## Decisions
## Audit

No findings; checked CUE-041, CUE-042, CUE-043
## Provenance

- evals 2026-12-22T04:31:35.780575Z agent=manual fireweed=0.3.1 playbook=5e05bacdae954379b468564c11429c5532016e26a7afbcd418f9bdb9441e151c tests=43 failing=3 passing=40
- audit 2026-12-22T04:32:01.79626Z agent=manual fireweed=0.3.1 playbook=af82dfbbb21a41a13c693f48de95ff7540e3b1a20f18c8f6a1a65e0106b7dc96 tests=0 failing=0 passing=0
- impl 2026-12-22T04:33:02.326473Z agent=manual fireweed=0.3.1 playbook=5f856d6bcab308b9ff1a8a7c03b9d2547744112aba81dd30dea8f61ec8062b03 tests=43 failing=0 passing=43

