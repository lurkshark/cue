---
module: cue
phase: applied
run: 20261222T043850-c62e58c0316c5797db089948
---

## Motivation

A director who already knows the exact repair should be able to commit it in one invocation and safely retry after an interrupted response. Reuse the audition engine and choice checks.

## Interface

Use cue.Run. Direct application is for a single trusted option. Nonzero errors use error.code.

## Added

### CUE-050
`cue run --apply FILE [--room WAV] --revision REV --key KEY --reason TEXT` MUST directly install one option at the current issue revision, with the same receipt fields, edit playback, frozen evidence and undo as apply. Save no competing proposals. Identical retries (including stdin) MUST return the original receipt even after undo. Reusing a key with different script bytes, room bytes, revision or reason returns KEY_CONFLICT without changes.

### CUE-051
Direct application MUST reject a stale revision with STALE_PROJECT, consultative policy with PRODUCER_REQUIRED, blank reason with INVALID_REASON, and multiple options, blank key or late script error with INVALID_RECIPE. Leave project and media unchanged on these failures. Help MUST explain direct application and the retry key.

## Modified

## Removed

## Decisions
## Audit

No findings; checked CUE-050, CUE-051
## Provenance

- evals 2026-12-22T04:39:20.711612Z agent=manual fireweed=0.3.1 playbook=5e05bacdae954379b468564c11429c5532016e26a7afbcd418f9bdb9441e151c tests=51 failing=2 passing=49
- audit 2026-12-22T04:39:44.683636Z agent=manual fireweed=0.3.1 playbook=af82dfbbb21a41a13c693f48de95ff7540e3b1a20f18c8f6a1a65e0106b7dc96 tests=0 failing=0 passing=0
- impl 2026-12-22T04:40:33.823616Z agent=manual fireweed=0.3.1 playbook=5f856d6bcab308b9ff1a8a7c03b9d2547744112aba81dd30dea8f61ec8062b03 tests=51 failing=0 passing=51

