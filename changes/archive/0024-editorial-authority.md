---
module: cue
phase: applied
run: 20261222T131150-35fa6ccfa94af4a2c77456d1
---

## Motivation

A reversible chime edit is different from spending money to replace an otherwise good performance.

## Interface

cue decide issue:ID edit|regenerate|accept --revision VERSION --reason TEXT [--actor agent|producer]. Each remedy carries significant and additional_spend flags.

Change policy after an agent selects an edit. Reopen the issue, discover who may now act and record a fresh decision under the new policy.

Use the retained cue.Run or cue.RunWith boundary. See cue-design.md §§ 7–10.

## Added

### CUE-062
Under delegated policy allow a reversible local agent choice but require a recorded producer choice for significant changes and extra spending. Under consultative require the producer for every remedy. Under autonomous allow choices within the brief, subject to separate purchase checks. A blocked choice MUST explain who may act and leave the issue open.

### CUE-063
Persist one selected resolution, actor, reason and new issue version. Reject unavailable remedies, stale versions and blank reasons. A regeneration choice MUST surface revised direction as the next task without submitting. An acceptance MUST request a recheck. An edit MUST lead to audition and verification. Bind the choice to the issue version, evidence digest and policy. Policy or evidence changes require a fresh decision against verified evidence. Preserve prior rationale.

## Modified

## Removed

## Decisions

- Omitting `--actor` records an agent choice. A producer choice passed via `--actor producer` follows the existing CLI convention for reporting the producer's decision.

- The remedy flags are JSON booleans. Reports filed in the original format remain readable, and a local edit with neither flag set may still be chosen under delegated policy.

- The decision receipt and issue detail return the active choice in `resolution` with `action`, `actor`, `reason`, `based_on`, `audio_sha256`, and `policy`. The `based_on` field records the supplied issue version, and the top-level `issue_version` identifies the resulting issue state independently of the project content revision.

- An effective policy change after a selection exposes a fresh issue version and no active resolution. Issue detail retains superseded choices in chronological order in `prior_resolutions`, even when the policy returns to a previous mode.

- Resume leads with the earliest open issue in an active scene, then the earliest selected remedy awaiting follow-up. If the cited original is missing or altered, resume asks for the exact bytes to be restored or for a fresh report and decision about different audio.

## Notes

- The existing module suite passed with CGO disabled and offline Go dependency resolution. The focused fail-first run compiled and exercised the CLI through the retained facade. CUE-062 failed because issue intake rejects the remedy flags. CUE-063 also reached `decide issue:ID` via an existing-format report and got the approval-ledger usage error.

- The retained facade needs no stub. Implementation-writable entry points are `packages/cue/internal/entry/decide.go`, `issues.go`, `run.go`, and `help.go`. Policy and evidence binding, resolution history, and resume can use `packages/cue/internal/project/issues.go`, `interview.go`, `catalog.go`, and `setup.go`, or a new internal file beside the issue catalog.

- `fireweed verify editorial-authority` passed the evals phase with CGO disabled, offline Go dependency resolution, and temporary caches. Fireweed reported existing case-count warnings for CUE-005, CUE-013, CUE-018, and CUE-060. The full module suite passed again with the new fail-first cases excluded.

- The CUE-060 through CUE-063 facade tests and full `fireweed verify editorial-authority` passed in implementation with CGO disabled and offline Go dependency resolution. An offline CLI smoke test confirmed legacy catalog rows, strict remedy flag types, one winner for concurrent choices, policy reopening, and recovery of damaged original evidence.
## Audit

No findings; checked CUE-062, CUE-063
## Provenance

- evals 2026-12-22T13:16:47.184841Z agent=codex fireweed=0.3.1 playbook=5e05bacdae954379b468564c11429c5532016e26a7afbcd418f9bdb9441e151c tests=405 failing=15 passing=386
- audit 2026-12-22T13:17:18.853187Z agent=codex fireweed=0.3.1 playbook=af82dfbbb21a41a13c693f48de95ff7540e3b1a20f18c8f6a1a65e0106b7dc96 tests=0 failing=0 passing=0
- impl 2026-12-22T13:23:45.689545Z agent=codex fireweed=0.3.1 playbook=5f856d6bcab308b9ff1a8a7c03b9d2547744112aba81dd30dea8f61ec8062b03 tests=408 failing=0 passing=404

