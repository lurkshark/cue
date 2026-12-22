---
module: cue
phase: applied
run: 20261222T040238-cc155cff584a8c4362a56943
---

## Motivation

An interrupted or manually restored project may already contain a link at the recording destination. Reusing that link can lose the only playable copy when the supplied file moves.

## Interface

Use cue.Run and test-owned files. Exercise a storage collision at .cue/<lowercase SHA-256>.wav with one external recording. Ordinary caller paths may still be symlinks.

## Added

### CUE-033
When the destination is a symlink or a hard link to the input, import take MUST fail with nonzero exit and error.code MEDIA_CONFLICT, leaving next, the link and input unchanged. After clearing the collision, retry MUST succeed with a take playable after moving the external recording.

### CUE-034
If a stored take is replaced by a symlink, even to identical audio, review MUST fail with nonzero exit and error.code DAMAGED_TAKE without writing an excerpt or changing next. Restoring the original stored file MUST restore playback.

## Modified

## Removed

## Decisions
## Provenance

- evals 2026-12-22T04:02:59.261855Z agent=manual fireweed=0.3.1 playbook=5e05bacdae954379b468564c11429c5532016e26a7afbcd418f9bdb9441e151c tests=34 failing=2 passing=32
- audit 2026-12-22T04:03:06.813034Z agent=manual fireweed=0.3.1 playbook=af82dfbbb21a41a13c693f48de95ff7540e3b1a20f18c8f6a1a65e0106b7dc96 tests=0 failing=0 passing=0
- impl 2026-12-22T04:03:25.581064Z agent=manual fireweed=0.3.1 playbook=5f856d6bcab308b9ff1a8a7c03b9d2547744112aba81dd30dea8f61ec8062b03 tests=34 failing=0 passing=34

## Audit

No findings; checked CUE-033, CUE-034
