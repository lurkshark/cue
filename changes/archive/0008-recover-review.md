---
module: cue
phase: applied
run: 20261222T033740-782e8d7dd882e36cb86f4c36
---

## Motivation

During the ferry exercise the note about the quiet tail displaced the observation about the third strike in next. A director starting without chat needs to discover the offline workflow and recover the observation behind the next decision.

## Interface

Use cue.Run. Keep help available independently of project state and keep complete listening history out of the default next response.

## Added

### CUE-025
After take import, `cue show notes` MUST return exit 0, project, revision, ref, sha256 and notes in report order for only the current revision and take, empty when none. Include start_frame, end_frame and text per note. With reports, next MUST point to cue show notes without embedding the entire history. Reading MUST preserve next.

### CUE-026
`cue help` and `cue --help` MUST return exit 0 with a guidance string outside projects and inside a malformed project without modifying files. Explain init and next, --project, next_args placeholders, brief and scene discovery, PCM WAV take import, review frame units and exclusive end, listening before reporting via note_args and how to retrieve notes.

## Modified

## Removed

## Decisions
## Provenance

- evals 2026-12-22T03:38:05.033073Z agent=manual fireweed=0.3.1 playbook=5e05bacdae954379b468564c11429c5532016e26a7afbcd418f9bdb9441e151c tests=26 failing=2 passing=24
- audit 2026-12-22T03:38:11.520579Z agent=manual fireweed=0.3.1 playbook=af82dfbbb21a41a13c693f48de95ff7540e3b1a20f18c8f6a1a65e0106b7dc96 tests=0 failing=0 passing=0
- impl 2026-12-22T03:38:29.807956Z agent=manual fireweed=0.3.1 playbook=5f856d6bcab308b9ff1a8a7c03b9d2547744112aba81dd30dea8f61ec8062b03 tests=26 failing=0 passing=26

## Audit

No findings; checked CUE-025, CUE-026
