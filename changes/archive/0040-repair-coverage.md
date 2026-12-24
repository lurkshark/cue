---
module: cue
phase: applied
run: 20261222T172919-9c41cbfc1b11166973f6a742
---

## Motivation

After a cut, directors need to resume listening to the repair without losing the original pass or confusing timeline positions.

## Interface

cue review edit:ID --page N and --heard, cue status SCENE, cue next, cue show edit:ID. Use a move, a repeated span and an overlapping fade.

Use the retained cue.Run or cue.RunWith boundary. See cue-design.md §§ 4, 6, 8, 11.

## Added

### CUE-103
Expose independent raw and edited progress, map result frames to source spans including both sides of a crossfade, and mark generated silence. The active repair MUST lead to affected output windows on resume. Raw observations remain available without granting edited coverage.

### CUE-104
Bind a heard interval to the exact edited audio identity. If the edit changes, earlier progress MUST remain attributable without covering different output. Restore the earliest outstanding check and identify the verified edit after a later pass. Reject raw clock offsets offered for edited evidence.

## Modified

## Removed

## Decisions

- An edited review page returns `time_map.spans` clipped to the page. Result frames stay absolute on the 48 kHz edit clock, source contributors use the existing source-aligned frame map, and generated silence uses `kind: "gap"`.
- A later edit that moves or changes a previously verified passage makes the check outstanding again. Its earlier pass remains in issue history with the original edit identity.

## Notes

- `CGO_ENABLED=0 GOPROXY=off go test ./packages/cue/evals -run '^Test_CUE_10[34]_' -count=1 -v` compiled and exercised both IDs through `cue.RunWith` with synthetic audio. CUE-103 reached page 2 of the committed edit, where the page omitted the contributors present in `show edit:ID`. CUE-104 committed the second trim and found that `next` still reported the earlier pass and led with the later issue, skipping the earlier passage at its new position.
- The implementation-writable paths are `packages/cue/internal/entry/review.go` and `packages/cue/internal/project/review.go` for page maps, and `packages/cue/internal/project/repair.go`, `issue_resolution.go`, and `issue_verification.go` for repair validity, issue history, and resume. The retained facade provides runtime fail-first evidence without a stub.
- `CGO_ENABLED=0 GOPROXY=off fireweed verify repair-coverage` passed the evals phase with 664 passing cases, 2 skipped cases, and the 2 expected fail-first cases. Existing B02 case-count warnings remain for CUE-005, CUE-013, CUE-018, and CUE-060.
- `CGO_ENABLED=0 GOPROXY=off fireweed verify repair-coverage` passed implementation verification with 666 passing cases, 2 skipped, and all boundary checks passing. The same four B02 case-count warnings remain.
- Temporary offline facade checks also passed for a distant edit preserving a pass, two successive rechecks retaining all three edit identities, and moved replacement silence returning to the check queue and requiring a fresh choice after a failed recheck.
- The shared edit writer in `packages/cue/internal/project/run_commit.go` calls the recheck recorder inside the edit transaction for both direct commits and saved proposals.
## Audit

No findings; checked CUE-103, CUE-104
## Provenance

- evals 2026-12-22T17:35:31.885563Z agent=manual fireweed=0.3.1 playbook=5e05bacdae954379b468564c11429c5532016e26a7afbcd418f9bdb9441e151c tests=668 failing=2 passing=664
- audit 2026-12-22T17:35:58.224879Z agent=codex fireweed=0.3.1 playbook=af82dfbbb21a41a13c693f48de95ff7540e3b1a20f18c8f6a1a65e0106b7dc96 tests=0 failing=0 passing=0
- impl 2026-12-22T17:43:16.587485Z agent=manual fireweed=0.3.1 playbook=5f856d6bcab308b9ff1a8a7c03b9d2547744112aba81dd30dea8f61ec8062b03 tests=668 failing=0 passing=666

