---
module: cue
phase: applied
run: 20261222T044302-45e9363063b9bcfa370207f6
---

## Motivation

The Weather handoff left the chosen ID and rationale, but show issue no longer exists on the new revision. A listener needs the sibling auditions to judge the pause independently and the live verdict distinguished from the original pending receipt.

## Interface

Use cue.Run. Recover comparison evidence by the chosen ID without listing unrelated proposals or returning media.

## Added

### CUE-052
After apply, show ID MUST include comparison listing just the frozen batch in order with id, label, frames and sha256 per entry. Show active true for the installed choice, false for siblings. Include the current verification for the active ID matching next alongside its immutable receipt. Another session MUST be able to replay a sibling from this list without changing the decision.

### CUE-053
After undo, next MUST expose last_undo with id, revision and reason. show ID using that ID MUST return active false and the same comparison with the original receipt and checks, preserving next. Help MUST explain recovering alternatives after selection.

## Modified

## Removed

## Decisions
## Audit

No findings; checked CUE-052, CUE-053
## Provenance

- evals 2026-12-22T04:43:26.042886Z agent=manual fireweed=0.3.1 playbook=5e05bacdae954379b468564c11429c5532016e26a7afbcd418f9bdb9441e151c tests=56 failing=2 passing=54
- audit 2026-12-22T04:43:50.018665Z agent=manual fireweed=0.3.1 playbook=af82dfbbb21a41a13c693f48de95ff7540e3b1a20f18c8f6a1a65e0106b7dc96 tests=0 failing=0 passing=0
- impl 2026-12-22T04:44:11.502631Z agent=manual fireweed=0.3.1 playbook=5f856d6bcab308b9ff1a8a7c03b9d2547744112aba81dd30dea8f61ec8062b03 tests=56 failing=0 passing=56

