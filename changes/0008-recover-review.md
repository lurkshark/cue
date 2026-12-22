---
module: cue
---

## Motivation

During the ferry exercise the note about the quiet tail displaced the observation about the third strike in next. A director starting without chat needs to discover the offline workflow and recover the observation behind the next decision.

## Interface

Use cue.Run. Keep help available independently of project state and keep complete listening history out of the default next response.

## Added

### new:review-history
After take import, `cue show notes` MUST return exit 0, project, revision, ref, sha256 and notes in report order for only the current revision and take, empty when none. Include start_frame, end_frame and text per note. With reports, next MUST point to cue show notes without embedding the entire history. Reading MUST preserve next.

### new:offline-help
`cue help` and `cue --help` MUST return exit 0 with a guidance string outside projects and inside a malformed project without modifying files. Explain init and next, --project, next_args placeholders, brief and scene discovery, PCM WAV take import, review frame units and exclusive end, listening before reporting via note_args and how to retrieve notes.

## Modified

## Removed

## Decisions
