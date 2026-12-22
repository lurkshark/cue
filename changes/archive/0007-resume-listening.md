---
module: cue
phase: applied
run: 20261222T033554-50160cf63ea4ea265381b0c6
---

## Motivation

A new director needs the previous observation and the first passage still unheard. Design section 7 separates playback, explicit reports and approval.

## Interface

Use cue.Run after take import. One take is immutable. The review response supplies note_args for the played interval with a NOTE placeholder. Ranges use half-open source frames. Never infer listening or approval.

## Added

### CUE-022
`cue review take:performance --heard START END --note TEXT --revision REV` from review note_args MUST record the listener's nonblank observation at the current revision without changing it. Return exit 0 with project, revision and source sha256. Reopened next MUST include that identity and last_note with start_frame, end_frame and text for the latest report on this revision. Earlier revisions give no coverage.

### CUE-023
For reported ranges next MUST return heard_frames counting the union once, coverage partial and review next_args starting at the earliest uncovered frame, ending at the next covered frame, ten seconds or EOF, whichever comes first. With full coverage return coverage complete, no next_args and guidance distinguishing coverage from approval. Retrieval MUST leave reported progress unchanged.

### CUE-024
A stale revision MUST return STALE_PROJECT. Negative, nonnumeric, reversed, empty or out-of-bounds intervals return INVALID_RANGE. Whitespace-only text returns INVALID_NOTE. All three diagnostics MUST be in error.code with nonzero exit and preserve next.

## Modified

## Removed

## Decisions
## Provenance

- evals 2026-12-22T03:36:22.745463Z agent=manual fireweed=0.3.1 playbook=5e05bacdae954379b468564c11429c5532016e26a7afbcd418f9bdb9441e151c tests=24 failing=3 passing=21
- audit 2026-12-22T03:36:30.268968Z agent=manual fireweed=0.3.1 playbook=af82dfbbb21a41a13c693f48de95ff7540e3b1a20f18c8f6a1a65e0106b7dc96 tests=0 failing=0 passing=0
- impl 2026-12-22T03:36:57.184708Z agent=manual fireweed=0.3.1 playbook=5f856d6bcab308b9ff1a8a7c03b9d2547744112aba81dd30dea8f61ec8062b03 tests=24 failing=0 passing=24

## Audit

No findings; checked CUE-022, CUE-023, CUE-024
