---
module: cue
phase: applied
run: 20261222T033013-2137c7edc7d86bde8dfecda5
---

## Motivation

Resume a producer conversation without repeating answered questions. Give the director a readable copy of agreed choices before scripting (design sections 3 and 10).

## Interface

Use cue.Run with the same project selection and JSON conventions as next. Begin after story import. No generation or provider configuration.

## Added

### CUE-012
`cue brief` with one or more pairs of --approach, --audience, --sound or --strategy and a value MUST save supplied fields together, preserving omitted fields and the story. A changed brief returns exit 0 with project and a new revision. `cue show brief` MUST reopen the current project, revision and a brief object with the saved strings under the flag names without dashes.

### CUE-013
Until scripting, next MUST return the current project, revision and next_args for brief with placeholders for the current unanswered question. Ask for missing approach or audience at stage brief before asking for strategy. With both known and no strategy, stage strategy MUST explain in guidance that integrated keeps one performance together and layered allows independent sound changes. With all three answers, stage scene MUST guide the director to prepare a voice and script. Sound is optional.

### CUE-014
A blank answer, unknown flag or strategy other than integrated or layered MUST fail with nonzero exit and error.code INVALID_BRIEF, preserving the entire brief and revision.

### CUE-015
`cue export brief PATH` MUST write readable Markdown at a new caller-relative path containing the project, revision, source:story and all saved answers, returning exit 0 without changing revision. An existing file MUST be preserved with nonzero exit and error.code OUTPUT_EXISTS.

## Modified

## Removed

## Decisions
## Provenance

- evals 2026-12-22T03:30:40.947459Z agent=manual fireweed=0.3.1 playbook=5e05bacdae954379b468564c11429c5532016e26a7afbcd418f9bdb9441e151c tests=15 failing=4 passing=11
- audit 2026-12-22T03:30:47.147088Z agent=manual fireweed=0.3.1 playbook=af82dfbbb21a41a13c693f48de95ff7540e3b1a20f18c8f6a1a65e0106b7dc96 tests=0 failing=0 passing=0
- impl 2026-12-22T03:31:20.207229Z agent=manual fireweed=0.3.1 playbook=5f856d6bcab308b9ff1a8a7c03b9d2547744112aba81dd30dea8f61ec8062b03 tests=15 failing=0 passing=15

## Audit

No findings; checked CUE-012, CUE-013, CUE-014, CUE-015
