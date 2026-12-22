---
module: cue
---

## Motivation

The director isolated a clean knock and needs to hear it after the report. The ferry calls for three lengths of room sound in the same gap. Use one bounded Starlark loop and the same cut list for both experiments.

## Interface

Use cue.Run with a current issue, mono or stereo 16-bit PCM at 24 or 48 kHz. Resolve explicit files from the caller. Scripts have no file access. Use trusted recipes only.

## Added

### new:preview
`cue run FILE [--room WAV] --out DIR` (FILE - for stdin) MUST preview without project writes. Return exit 0, project, revision, issue_id, take_sha256, supplied room_sha256 and ordered options with label, frames, path, WAV sha256 and clips. Starlark for loops over integer lists can call option(label, clip, ...) with string or integer labels (reported as strings). Each option independently joins raw take(start,end) or supplied room(start,end) clips in order in a new directory.

### new:clock
Each WAV MUST be stereo PCM16 at 48000 Hz with hard joins. Preserve 48 kHz samples, duplicate mono across channels, interpolate 24 kHz halfway toward the next sample within the clip (truncate toward zero, hold final sample). Report each clip's source (take or room), start and end in original frames and out_start and out_end in output frames, all half-open.

### new:limits
With no issue return NO_ISSUE. Invalid script, load, ambient file access, empty or past-end clip, missing room binding, duplicate label or exceeding limits (8192 script bytes, six options, 16 clips each, 60 output seconds each) MUST return INVALID_RECIPE. Existing output directory returns OUTPUT_EXISTS. All failures MUST be nonzero with error.code, leaving no output or project change even on a late bad clip. Help MUST explain preview, loops, room and source frames.

## Modified

## Removed

## Decisions
