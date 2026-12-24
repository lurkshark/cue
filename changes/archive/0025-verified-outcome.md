---
module: cue
phase: applied
run: 20261222T132346-e5b676e986180ef1ff31aa1a
---

## Motivation

A later pronunciation correction should supersede an earlier exception without hiding it.

## Interface

cue verify ISSUE VERSION pass|fail REF START_MS END_MS --evidence TEXT; cue issues ID; cue history issue:ID. Exercise acceptance first and test unavailable results as failures. Later changes exercise committed edits and replacements.

Use the retained cue.Run or cue.RunWith boundary. See cue-design.md §§ 7–10.

## Added

### CUE-064
Cue MUST require a selected remedy, current issue version, nonempty evidence and valid window on the applicable current audio. Acceptance rechecks the cited original. A replacement must identify a new recording. A repair must identify the committed result. Block verification of unavailable results. Reject stale, unrelated or preview-only evidence.

### CUE-065
Pass MUST record result identity, exact range, actor and outcome and close the issue. Fail MUST retain evidence and reopen a choice. A new issue may explicitly supersede a resolved one. Show only current outcomes in the handoff and all events in history. No action here grants approval.

## Modified

## Removed

## Decisions

- `verify` takes the bare issue ID and records the CLI actor as `agent`. Each recorded check advances `issue_version` independently of the project content revision.

- `issues ID` exposes a passing check as `verification` with `ref`, `audio_sha256`, `stage`, `start_ms`, `end_ms`, `actor`, `outcome`, and `evidence`. The handoff in `next` exposes current passing checks in `issue_outcomes`, with each entry carrying the issue `id` and `verification` summary.

- The report's optional `supersedes` field takes the bare ID of a resolved issue. Filing the successor removes the earlier outcome from the handoff and records a link from the earlier issue to its successor.

- `history issue:ID` returns the issue reference and a chronological `history` array. Events use `action` values `file`, `decide`, `verify`, and `supersede` for filing, choosing, checking, and supersession, with `resolution`, `verification`, and `superseded_by` on the corresponding events.

- Supersession advances the predecessor's issue version and permits one direct successor. A further correction can supersede the successor after it passes verification.

## Notes

- The focused offline eval run compiled and reached `verify` through the retained CLI facade. CUE-064 received `USAGE` for the valid acceptance recheck and for unavailable results that need actionable diagnostics. CUE-065 received `USAGE` when recording both a failed recheck and a passing exception that a later issue would supersede.

- `fireweed verify verified-outcome` passed in the evals phase with CGO disabled, Go dependency resolution offline, and temporary caches. The existing module suite passed with CUE-064 and CUE-065 excluded. Fireweed reported existing case-count warnings for CUE-005, CUE-013, CUE-018, and CUE-060.

- The retained facade needs no stub. Command dispatch, help, issue detail, and the handoff can use the implementation-writable `packages/cue/internal/entry/run.go`, `help.go`, and `issues.go`. Verification, supersession, and event history can use `packages/cue/internal/project/issues.go`, `issue_resolution.go`, `catalog.go`, and `setup.go` or a new internal sibling file. Successful committed repair and replacement verification are exercised by later changes.

- The implementation passed the focused CUE-064 and CUE-065 facade evals and `fireweed verify verified-outcome` with CGO disabled and Go dependency resolution offline. The prior case-count warnings remained. An offline CLI smoke test covered competing checks, a policy change after a pass, successor retries, and rejection of a second direct successor.
## Audit

No findings; checked CUE-064, CUE-065
## Provenance

- evals 2026-12-22T13:28:59.850542Z agent=codex fireweed=0.3.1 playbook=5e05bacdae954379b468564c11429c5532016e26a7afbcd418f9bdb9441e151c tests=424 failing=16 passing=404
- audit 2026-12-22T13:29:21.354507Z agent=codex fireweed=0.3.1 playbook=af82dfbbb21a41a13c693f48de95ff7540e3b1a20f18c8f6a1a65e0106b7dc96 tests=0 failing=0 passing=0
- impl 2026-12-22T13:35:19.765119Z agent=codex fireweed=0.3.1 playbook=5f856d6bcab308b9ff1a8a7c03b9d2547744112aba81dd30dea8f61ec8062b03 tests=424 failing=0 passing=420

