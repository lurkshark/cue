---
module: cue
phase: applied
run: 20261222T042645-e400fd156a9d16b620e61085
---

## Motivation

The director isolated a clean knock and needs to hear it after the report. The ferry calls for three lengths of room sound in the same gap. Use one bounded Starlark loop and the same cut list for both experiments.

## Interface

Use cue.Run with a current issue, mono or stereo 16-bit PCM at 24 or 48 kHz. Resolve explicit files from the caller. Scripts have no file access. Use trusted recipes only.

## Added

### CUE-038
`cue run FILE [--room WAV] --out DIR` (FILE - for stdin) MUST preview without project writes. Return exit 0, project, revision, issue_id, take_sha256, supplied room_sha256 and ordered options with label, frames, path, WAV sha256 and clips. Starlark for loops over integer lists can call option(label, clip, ...) with string or integer labels (reported as strings). Each option independently joins raw take(start,end) or supplied room(start,end) clips in order in a new directory.

### CUE-039
Each WAV MUST be stereo PCM16 at 48000 Hz with hard joins. Preserve 48 kHz samples, duplicate mono across channels, interpolate 24 kHz halfway toward the next sample within the clip (truncate toward zero, hold final sample). Report each clip's source (take or room), start and end in original frames and out_start and out_end in output frames, all half-open.

### CUE-040
With no issue return NO_ISSUE. Invalid script, load, ambient file access, empty or past-end clip, missing room binding, duplicate label or exceeding limits (8192 script bytes, six options, 16 clips each, 60 output seconds each) MUST return INVALID_RECIPE. Existing output directory returns OUTPUT_EXISTS. All failures MUST be nonzero with error.code, leaving no output or project change even on a late bad clip. Help MUST explain preview, loops, room and source frames.

## Modified

## Removed

## Decisions
## Audit

No findings; checked CUE-038, CUE-039, CUE-040
## Provenance

- evals 2026-12-22T04:27:39.648384Z agent=manual fireweed=0.3.1 playbook=5e05bacdae954379b468564c11429c5532016e26a7afbcd418f9bdb9441e151c tests=40 failing=3 passing=37
- audit 2026-12-22T04:28:12.445283Z agent=manual fireweed=0.3.1 playbook=af82dfbbb21a41a13c693f48de95ff7540e3b1a20f18c8f6a1a65e0106b7dc96 tests=0 failing=0 passing=0
- impl 2026-12-22T04:30:16.06517Z agent=manual fireweed=0.3.1 playbook=5f856d6bcab308b9ff1a8a7c03b9d2547744112aba81dd30dea8f61ec8062b03 tests=40 failing=0 passing=40

