---
module: cue
phase: applied
run: 20261222T165406-7cdff72edd9a446faea4ee8d
---

## Motivation

The editor choosing a pause may be different from the one who prepared it.

## Interface

cue apply ID --reason TEXT, cue next, cue history, cue verify. Use two processes.

After saving, introduce a new overlapping defect or change the policy. Applying the old choice must leave the active edit and decisions unchanged. A note on its own still allows application.

Use the retained cue.Run or cue.RunWith boundary. See cue-design.md §§ 4, 6, 8, 11.

## Added

### CUE-098
Apply MUST validate project, base revision, exact inputs, renderer, policy, decisions, caller and expiry, then commit the chosen saved operations once and issue a durable receipt without reevaluating scripts. Corresponding full-render frames MUST equal the stereo audition. Keep the source and link the chosen comparison. Recompute affected issues on apply. A new overlapping defect, changed evidence or superseded remedy blocks a saved option even with unchanged audio.

### CUE-099
Reject expired, foreign, stale, altered or unauthorized choices and siblings of a committed choice with explicit reason and fresh-preview guidance. Competing writers can commit only one alternative. A listening note alone MUST NOT invalidate an otherwise applicable plan. A note advances the decision token without changing the underlying approval or proposal applicability.

### CUE-100
A repeated successful apply MUST return that specific historical receipt without reactivating it after newer work. next MUST expose pending choices or the affected verification window after selection. Reject verifying a discarded alternative as the chosen repair.

## Modified

## Removed

## Decisions

- Apply returns a `receipt` with the existing run receipt fields and a `proposal` field for the selected comparison member. `cue history PROPOSAL_ID` returns the same receipt under `receipt` alongside the current project identity and revision.
- The CLI records the apply actor as `agent`. A producer's required remedy choice follows the existing `cue decide issue:ID --actor producer` convention.
- The first successful apply fixes the recorded reason. Later invocations with that proposal ID and a valid reason return the historical receipt alongside the live project identity and revision.
- `next` exposes applicable options in `pending_choices` and identifies the committed result and its half-open 48 kHz frame interval in `verification_window` when rechecking leads the handoff.
- Proposals saved before this change remain available for inspection and playback and require a fresh preview before selection.

## Notes

- `CGO_ENABLED=0 GOPROXY=off go test ./packages/cue/evals -run '^Test_CUE_09[89]_|^Test_CUE_100_' -count=1` built and reached the public facade. All eight new evals have runtime fail-first evidence across CUE-098–100. Valid `cue apply` calls return `USAGE`, and `cue next` returns the raw issue excerpt without exposing pending choices.
- The evals use separate processes, offline transports and synthetic PCM. They cover the changed recipe and fresh cache, exact stereo frames, source and frozen WAV damage, expiry, foreign projects, content and policy changes, new overlapping and shifted issues, changed evidence, supersession, listening notes, competing writers, receipt retries and verification of the selected edit.
- `CGO_ENABLED=0 GOPROXY=off fireweed verify apply-frozen-choice` passed the evals phase. It reported existing B02 case-count warnings for CUE-005, CUE-013, CUE-018 and CUE-060. `CGO_ENABLED=0 GOPROXY=off go test -count=1 ./... -skip '^Test_CUE_09[89]_|^Test_CUE_100_'` passed the existing suite.
- Implementation can use the writable command dispatch, help, history and handoff paths in `packages/cue/internal/entry/run.go`, `help.go`, `proposals.go` and `issues.go`. The writable catalog transaction, repair validation and verification paths are in `packages/cue/internal/project/proposals.go`, `run_commit.go`, `repair.go` and `issue_verification.go`. The retained facade supplies the fail-first diagnostic, so no stub is needed.
- `CGO_ENABLED=0 GOPROXY=off go test ./packages/cue/evals -run '^Test_CUE_09[3-9]_|^Test_CUE_100_' -count=1` passed. The offline process evals verified the frame match, issue conflict checks, preserved decision notes, competing selections, historical receipts, and the committed verification target.
- `CGO_ENABLED=0 GOPROXY=off go test -count=1 ./...` passed the full suite. `CGO_ENABLED=0 GOPROXY=off fireweed verify apply-frozen-choice` passed the implementation phase with the existing B02 case-count warnings for CUE-005, CUE-013, CUE-018, and CUE-060.

## Provenance

- evals 2026-12-22T17:02:59.920251Z agent=manual fireweed=0.3.1 playbook=5e05bacdae954379b468564c11429c5532016e26a7afbcd418f9bdb9441e151c tests=660 failing=18 passing=640
- audit 2026-12-22T17:03:22.355976Z agent=codex fireweed=0.3.1 playbook=af82dfbbb21a41a13c693f48de95ff7540e3b1a20f18c8f6a1a65e0106b7dc96 tests=0 failing=0 passing=0
- impl 2026-12-22T17:12:37.215549Z agent=manual fireweed=0.3.1 playbook=5f856d6bcab308b9ff1a8a7c03b9d2547744112aba81dd30dea8f61ec8062b03 tests=660 failing=0 passing=658

## Audit

No findings; checked CUE-098, CUE-099, CUE-100
