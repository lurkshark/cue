---
module: cue
phase: applied
run: 20261222T032420-b42a3185307d5a87283bb36c
---

## Motivation

A new director can lose the chat halfway through intake. Starting from a nested folder must resume the correct production and explain what to do first. See design sections 3 and 12.

## Interface

Exercise cue.Run once per invocation using the caller's working directory. Read a single JSON object from stdout. Paths in arguments are separate strings. No audio, scripting, source import or provider is required in this change.

## Added

### CUE-001
For an absent child of an existing directory, `cue init PATH` MUST return exit 0 with nonempty string fields `project` and `revision`, create a readable JSON object at PATH/.cue/project.json and leave an immediately discoverable production. Two creations MUST yield different project identities. Repeating init on that production MUST return nonzero with `error.code` equal to `PROJECT_EXISTS` and preserve its identity and revision.

### CUE-002
In a production awaiting its source, `cue next` MUST return exit 0 with the same `project` and `revision` as initialization, `stage` equal to `source`, a nonempty `guidance` string and `next_args` equal to ["import","source","PATH","--id","story"]. PATH is a placeholder for a file supplied by the agent. Reopening in a new invocation MUST preserve that result without advancing the project.

### CUE-003
For `next`, Cue MUST choose the closest .cue/project.json from the physical working directory upward, including the current directory. An inner intake MUST win over an outer one. A leading `--project PATH` MUST instead choose exactly that root, resolving relative PATH from the caller's directory, even inside a different project.

### CUE-004
When no marker exists, or an explicit root lacks a marker even when an ancestor has one, `next` MUST return nonzero with `error.code` equal to `NO_PROJECT` and an `error.hint` containing `--project`. When the selected marker contains malformed JSON it MUST instead return nonzero with `error.code` equal to `INVALID_PROJECT`. Neither failure may create a project, repair a marker or fall back to another production.

## Modified

## Removed

## Decisions
## Provenance

- evals 2026-12-22T03:25:16.21692Z agent=manual fireweed=0.3.1 playbook=5e05bacdae954379b468564c11429c5532016e26a7afbcd418f9bdb9441e151c tests=4 failing=4 passing=0
- audit 2026-12-22T03:25:26.644481Z agent=manual fireweed=0.3.1 playbook=af82dfbbb21a41a13c693f48de95ff7540e3b1a20f18c8f6a1a65e0106b7dc96 tests=0 failing=0 passing=0
- impl 2026-12-22T03:26:09.871367Z agent=manual fireweed=0.3.1 playbook=5f856d6bcab308b9ff1a8a7c03b9d2547744112aba81dd30dea8f61ec8062b03 tests=4 failing=0 passing=4

## Audit

No findings; checked CUE-001, CUE-002, CUE-003, CUE-004
