---
module: cue
---

## Motivation

An interrupted or manually restored project may already contain a link at the recording destination. Reusing that link can lose the only playable copy when the supplied file moves.

## Interface

Use cue.Run and test-owned files. Exercise a storage collision at .cue/<lowercase SHA-256>.wav with one external recording. Ordinary caller paths may still be symlinks.

## Added

### new:media-alias
When the destination is a symlink or a hard link to the input, import take MUST fail with nonzero exit and error.code MEDIA_CONFLICT, leaving next, the link and input unchanged. After clearing the collision, retry MUST succeed with a take playable after moving the external recording.

### new:linked-playback
If a stored take is replaced by a symlink, even to identical audio, review MUST fail with nonzero exit and error.code DAMAGED_TAKE without writing an excerpt or changing next. Restoring the original stored file MUST restore playback.

## Modified

## Removed

## Decisions
