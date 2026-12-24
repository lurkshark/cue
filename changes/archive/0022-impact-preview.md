---
module: cue
phase: applied
run: 20261222T124712-2dd5b56fc11ab1de8da4ada2
---

## Motivation

A producer wants to know what a revision will cost before authorizing it.

## Interface

cue impact line SCENE CUE TEXT, impact voice ID DIRECTION, impact bible TEXT, impact strategy ID. Return the identical dependency view from staged scripts when available.

Run the ordinary cue terms preview for setting and removing a reading shared across scenes. Compare impact with the actual changes in a separate copy. An imported recording without a provider receipt remains unassessed.

Use the retained cue.Run or cue.RunWith boundary. See cue-design.md §§ 7–10.

## Added

### CUE-057
Preview MUST identify changed fields, affected scenes, stale or reusable recordings, decisions that lose coverage and listening still needed. An unchanged input MUST produce an empty impact. Preserve the original revision, selected media, decisions and budget.

### CUE-058
A shared voice change MUST include every speaking scene and exclude others. A bible-only guidance edit MUST flag review independently of request changes. Imported audio with no provider inputs MUST report unassessed request identity. Invalid targets fail before staging.

### CUE-059
Glossary previews MUST include affected decisions, retained approvals, recording dependencies and listening work in addition to text changes. Report only affected scenes, distinguish unchanged recordings from unknown reuse, and leave project state untouched. Use the same dependency rules as other impact previews.

## Modified

## Removed

## Decisions

- Commands and staged scripts return the same dependency object under `impact`. It lists `changed_fields`, `affected_scenes`, `recordings`, `stale_decisions`, `retained_approvals`, and `listening`. The field names for these edits are `text`, `direction`, `bible`, `strategy`, and `reading`.

- Recording dependencies identify the scene, job, and selected take when one exists. Report the local dependency as `changed`, `unchanged`, or `added` as applicable, with an independent `request_identity` of `unassessed` for imports without receipts.

- The decision lists use target references. Stale decisions include approvals and revision requests that lose coverage, and retained approvals are reported for targets in the affected scenes. Listening work identifies the scene and, when specific to a recording job, the job.

- A strategy change that drops a recording job reports its dependency as `changed` and preserves the selected take reference when one exists. Listening includes added or changed jobs still required by the proposal and uncovered audio on unchanged selected jobs in affected scenes. A bible change requests a scene-level review.

- A glossary change with no spoken substitutions reports `reading` as changed and lists no affected scenes. Repeating an existing reading or removing an absent entry yields empty impact.

## Notes

- The focused Go eval run compiled and failed for all three assigned IDs. For CUE-057 and CUE-058, `cue impact` returns the generic `USAGE` response for valid previews and lacks target diagnostics. For CUE-059, set and remove return the expected spoken line changes, but the dependency object is absent. Public commits in separate project copies produced the expected ledger changes before those assertions failed.

- The public facade already compiles without a stub. Implementation-writable entry points are `packages/cue/internal/entry/run.go`, `help.go`, and `terms.go`. The shared comparison can live beside `packages/cue/internal/project/approval.go` and use the existing dependencies in `recording_check.go`, `review.go`, and `glossary.go`. The staged-script comparison and funded budget check are conditional on their public commands becoming available.

- The existing Cue suite passed with CUE-057 through CUE-059 excluded. `fireweed verify impact-preview` passed in the evals phase with CGO disabled, `GOPROXY=off`, and temporary Go and playback caches. Fireweed reported existing case-count warnings for CUE-005, CUE-013, and CUE-018.

- The focused CUE-057 through CUE-059 evals and `fireweed verify impact-preview` passed in implementation with CGO disabled, `GOPROXY=off`, and temporary Go and playback caches. The staged-script and funded-budget checks are conditional on commands absent from this phase. The existing case-count warnings remain.

- An offline CLI smoke check covered equivalent help routes, an unused glossary entry, an identical blank draft line, and switching from layered to integrated recording with an alternate approval. The preview reported the dropped job and the alternate decision, and project status matched before and after.

## Audit

No findings; checked CUE-057, CUE-058, CUE-059
## Provenance

- evals 2026-12-22T12:52:22.823892Z agent=codex fireweed=0.3.1 playbook=5e05bacdae954379b468564c11429c5532016e26a7afbcd418f9bdb9441e151c tests=362 failing=21 passing=337
- audit 2026-12-22T12:52:46.642421Z agent=codex fireweed=0.3.1 playbook=af82dfbbb21a41a13c693f48de95ff7540e3b1a20f18c8f6a1a65e0106b7dc96 tests=0 failing=0 passing=0
- impl 2026-12-22T12:59:09.667988Z agent=codex fireweed=0.3.1 playbook=5f856d6bcab308b9ff1a8a7c03b9d2547744112aba81dd30dea8f61ec8062b03 tests=362 failing=0 passing=358

