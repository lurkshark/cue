---
module: cue
phase: applied
run: 20261222T222713-77c3ff6499a39a2901437f68
---

## Motivation

After contradictory direction, restore one earlier kitchen treatment while retaining the newer causeway.

## Interface

project.program.history(), project.program.at(ID[, scene]), cue history program. Direct and proposed commits share history.

Use the retained cue.Run or cue.RunWith boundary. See cue-design.md §§ 6–9.

## Added

### CUE-137
Cue MUST return stable IDs, actor, decision reason, active flag, parent and changed scenes in chronology. Retrieve a complete stored assembly or one chapter's overrides including explicit gaps as an independent value. Original program audio and selected previews remain addressable.

### CUE-138
A new candidate MUST allow recalling one chapter into the current edit while keeping other chapters, order, sounds and decisions. Revalidate dependencies and reject stale pins. The resulting commit MUST have the previous current edit as parent. Missing history MUST give an actionable error.

## Modified

## Removed

## Decisions

- `project.program.history()` returns the same chronological rows as the `history` array in `cue history program`. Rows use `id`, `actor`, `reason`, `active`, `parent`, and `changed_scenes`, with scene references in `changed_scenes`.
- `project.program.at(ID)` returns the stored plan in the same editable shape as `project.program.edit()`. The chapter lookup uses a bare scene ID and the plan's override fields, preserving an explicit zero in `gap_before_ms` and leaving an absent gap out of the map. Merge the returned overrides into the current plan and use the existing staging and candidate calls to preview and propose the result.
- An unknown assembly edit ID returns `PROGRAM_EDIT_NOT_FOUND` with the ID as its subject and guidance to consult program history. A stale recalled dry pin uses the existing `INVALID_PROGRAM_PLAN` diagnostic and identifies the affected chapter.
- Chapter lookup includes the transition into that chapter and placements anchored to it. Absolute program placements are available through the complete plan.
- A catalog that saved only the active plan before assembly history can still use that plan. Its history starts with the first program edit committed after this change.

## Notes

- The offline evals reuse the public program and proposal fixtures. The tests cover a direct edit, a selected proposal, and a later direct edit, with a chapter recall that preserves the later order, causeway treatment, program-wide sound and producer decision. They compare selected stereo preview frames with the committed program.
- The focused CGO-disabled run compiled and failed for both assigned IDs. CUE-137 reached the absent hosted `Program.history` method. CUE-138 reached the missing CLI history route (`INVALID_DECISION_TARGET`) and the absent hosted `Program.at` method. The neighboring CUE-130, CUE-135, and CUE-136 evals passed. A temporary control using an explicitly authored chapter override passed through the retained facade, including preserved causeway approval and stale-pin rejection.
- `CGO_ENABLED=0 GOPROXY=off fireweed verify assembly-history` passed the evals phase and accepted fail-first evidence. The existing B02 case-count warnings were for CUE-005, CUE-013, CUE-018, CUE-060, and CUE-117.
- The implementation-writable paths for history persistence and retrieval are `packages/cue/internal/project/program_edit.go` and `run_commit.go`, with proposal application in `proposal_apply.go`. Hosted lookup and API registration can use `packages/cue/internal/hosted/program.go` and `registry.go`. CLI history routing and help can use `packages/cue/internal/entry/run.go` and `help.go`. The retained facade needs no stub.
- `CGO_ENABLED=0 GOPROXY=off fireweed verify assembly-history` passed the impl phase. It reported the same five B02 case-count warnings as the evals phase.
- Focused offline evals passed for CUE-072, CUE-128 through CUE-131, and CUE-135 through CUE-138. A CGO-disabled CLI smoke check confirmed empty history on a new project, the missing-ID diagnostic in eval mode, and the API and CLI help entries.

## Audit

No findings; checked CUE-137, CUE-138
## Provenance

- evals 2026-12-22T22:34:14.808634Z agent=manual fireweed=0.3.1 playbook=5e05bacdae954379b468564c11429c5532016e26a7afbcd418f9bdb9441e151c tests=910 failing=6 passing=904
- audit 2026-12-22T22:34:39.259085Z agent=manual fireweed=0.3.1 playbook=af82dfbbb21a41a13c693f48de95ff7540e3b1a20f18c8f6a1a65e0106b7dc96 tests=0 failing=0 passing=0
- impl 2026-12-22T22:40:13.918335Z agent=manual fireweed=0.3.1 playbook=5f856d6bcab308b9ff1a8a7c03b9d2547744112aba81dd30dea8f61ec8062b03 tests=910 failing=0 passing=910

