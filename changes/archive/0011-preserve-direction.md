---
module: cue
phase: applied
run: 20261222T040111-86eb260c04ce331e30cc8e63
---

## Motivation

The director can accidentally supply two readings for one line or conflicting answers in one brief command. Saving only the last value silently loses creative intent, especially when the saved scene cannot be replaced.

## Interface

Use cue.Run to supply a brief or scene before recording. Scene field names are lowercase and case-sensitive. The same field may occur in different objects.

## Added

### CUE-031
Repeated JSON keys within a scene, voice or cue object, including equivalent escaped names, or incorrectly cased keys MUST return nonzero with error.code INVALID_SCENE. Preserve next and allow a corrected scene with repeated fields across separate cues.

### CUE-032
Repeating a flag within a brief command MUST fail with nonzero exit and error.code INVALID_BRIEF, preserving the previous answers, revision and next. Updating a saved answer in a later command remains valid.

## Modified

## Removed

## Decisions
## Provenance

- evals 2026-12-22T04:01:28.994415Z agent=manual fireweed=0.3.1 playbook=5e05bacdae954379b468564c11429c5532016e26a7afbcd418f9bdb9441e151c tests=32 failing=2 passing=30
- audit 2026-12-22T04:01:38.099636Z agent=manual fireweed=0.3.1 playbook=af82dfbbb21a41a13c693f48de95ff7540e3b1a20f18c8f6a1a65e0106b7dc96 tests=0 failing=0 passing=0
- impl 2026-12-22T04:01:58.441536Z agent=manual fireweed=0.3.1 playbook=5f856d6bcab308b9ff1a8a7c03b9d2547744112aba81dd30dea8f61ec8062b03 tests=32 failing=0 passing=32

## Audit

No findings; checked CUE-031, CUE-032
