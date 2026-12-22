---
audit_rounds: 1
module: cue
phase: audit
run: 20261222T042311-fa3c4037520d4d0ddc3b407d
---

## Motivation

The Weather director had to bury a time-specific repair recommendation in raw notes. Another listen can displace it in next. Keep one explicit issue for this take revision so a later session can audition the right passage and compare remedies.

## Interface

Use cue.Run. An issue is evidence, separate from tasks, authority, verification and content.

## Added

### CUE-035
`cue issue N --revision REV --expect TEXT --compare TEXT` MUST cite the one-based Nth entry of current show notes. Return exit 0, project, unchanged revision and issue containing id, scene_id, expectation, comparison and observation (the exact raw note with digest, revision and source range). `cue show issue` recovers this after more notes and nested restart. next MUST include issue_id and point to cue show issue preserving coverage. Retire from both on brief change.

### CUE-036
Issue creation MUST fail nonzero with error.code STALE_PROJECT on stale revision, INVALID_NOTE for an absent or invalid report number, INVALID_ISSUE for blank expectation or comparison, and ISSUE_EXISTS for a second issue on the revision. Preserve next, notes and any issue. With no current issue show issue MUST fail with NO_ISSUE. Help and next after completed raw listening MUST explain creating an issue from a numbered report and considering local editing, a retake and acceptance without buying audio.

### CUE-037
The director tried scene --help and repair --help. Both commands MUST return exit 0 and embedded guidance like cue help, even outside projects and after scripting, without changing state. Explain that the saved script is fixed, how to note a discrepancy and how to request shorter frame ranges when a WAV exceeds the listening transport.

## Modified

## Removed

## Decisions
## Audit

- CUE-035: "the exact raw note with digest, revision and source range" — No assertion checks the observation’s digest and revision against the take receipt. Both could be missing from the note and observation.
- CUE-036: "creating an issue from a numbered report and considering local editing, a retake and acceptance without buying audio" — Neither guidance check asserts report numbering or that no audio purchase is needed.
- CUE-037: "when a WAV exceeds the listening transport" — Neither topic’s guidance check asserts when shorter frame ranges are needed.
## Provenance

- evals 2026-12-22T04:23:56.844358Z agent=manual fireweed=0.3.1 playbook=5e05bacdae954379b468564c11429c5532016e26a7afbcd418f9bdb9441e151c tests=37 failing=3 passing=34
- audit 2026-12-22T04:24:46.076088Z agent=manual fireweed=0.3.1 playbook=af82dfbbb21a41a13c693f48de95ff7540e3b1a20f18c8f6a1a65e0106b7dc96 tests=0 failing=0 passing=0
- evals 2026-12-22T04:25:01.433747Z agent=manual fireweed=0.3.1 playbook=5e05bacdae954379b468564c11429c5532016e26a7afbcd418f9bdb9441e151c tests=37 failing=3 passing=34

