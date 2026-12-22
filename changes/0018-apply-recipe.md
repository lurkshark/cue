---
module: cue
---

## Motivation

A director who already knows the exact repair should be able to commit it in one invocation and safely retry after an interrupted response. Reuse the audition engine and choice checks.

## Interface

Use cue.Run. Direct application is for a single trusted option. Nonzero errors use error.code.

## Added

### new:direct
`cue run --apply FILE [--room WAV] --revision REV --key KEY --reason TEXT` MUST directly install one option at the current issue revision, with the same receipt fields, edit playback, frozen evidence and undo as apply. Save no competing proposals. Identical retries (including stdin) MUST return the original receipt even after undo. Reusing a key with different script bytes, room bytes, revision or reason returns KEY_CONFLICT without changes.

### new:atomic
Direct application MUST reject a stale revision with STALE_PROJECT, consultative policy with PRODUCER_REQUIRED, blank reason with INVALID_REASON, and multiple options, blank key or late script error with INVALID_RECIPE. Leave project and media unchanged on these failures. Help MUST explain direct application and the retry key.

## Modified

## Removed

## Decisions
