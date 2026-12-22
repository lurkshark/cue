---
module: cue
phase: applied
run: 20261222T161200-f7a5ebaf490eb12e06071a6d
---

## Motivation

A director who knows the correct local repair should be able to apply it without storing alternatives.

## Interface

Hosted scene.edit.audio, scene.set_edit(audio, issue=...), scene.mix.render() and cue run --apply. Use a reversible repair under the configured policy.

For multiple issues, use project.link_repair(id, version) for each affected defect. A single issue= argument can bind the current version. Use the shared check for any operation persisting a correction. Try an omitted link, changed evidence, an unauthorized decision and an unrelated scene. A private preview may be heard before choosing.

Use the retained cue.Run or cue.RunWith boundary. See cue-design.md §§ 4, 6, 8, 11.

## Added

### CUE-092
Expose raw and active edit separately. Staging a replacement MUST update duration, mix, impact and timing immediately. A prior render value remains immutable. Validate source ownership. Allow private audition without a remedy decision. A preview never establishes authority or verification.

### CUE-093
Apply MUST commit the exact staged edit with provenance, keep originals and require rechecking its affected ranges. master and review MUST resolve the new version after restart. A linked verification must cite its current edited result. A stale source or changed policy blocks the commit.

### CUE-094
Before persisting a repair, Cue MUST derive affected unresolved issues from the scene, source and changed spans. Include shifted audio and issues awaiting verification. Require every affected issue’s current edit decision, actor authority, matching policy and intact evidence. Reject missing, unrelated or invalid links atomically. If scope is uncertain, identify the ambiguity and request clarification. Permit clearly unrelated work. Consultative corrections require a recorded producer choice.

## Modified

## Removed

## Decisions

- A raw issue can be ambiguous when the active edit contains multiple occurrences of its cited interval. If a proposed repair changes only one occurrence, ask which occurrence the issue refers to before applying the repair.
- Committed performance edits use the `edited` review stage. A staged edit with clipping can be auditioned privately, and apply rejects it before replacing the active edit.

## Notes

- `CGO_ENABLED=0 go test ./packages/cue/evals -run 'Test_CUE_09[234]_' -count=1` compiled and ran through the retained facade with synthetic PCM and an offline transport. Eight new top-level evals failed on the missing hosted `Scene.mix`, `Scene.edit`, or `Scene.set_edit` behavior, with a runtime failure for every assigned ID.
- The evals compare exact stereo samples and source-to-result maps across preview, commit, and reopen. They exercise current edited verification, missing and extra repair links, shifted and unverified issues, recorded producer decisions, and source and policy changes between script execution and the apply transaction.
- `CGO_ENABLED=0 fireweed verify stage-performance` passed the evals phase and accepted the fail-first evidence. It reported existing B02 case-count warnings for CUE-005, CUE-013, CUE-018, and CUE-060. `CGO_ENABLED=0 GOPROXY=off go test -count=1 ./... -skip '^Test_CUE_09[234]_'` passed the existing suite.
- The implementation-writable paths for CUE-092 are `packages/cue/internal/hosted/` for the Scene bindings and `packages/cue/internal/project/working_copy.go` and `impact.go` for staged state and derived impact. For CUE-093, use `packages/cue/internal/project/run_commit.go`, `mix.go`, `review.go`, and `issue_verification.go` for persistence and resolution of the committed result. CUE-094 can use the same commit boundary and the current issue state in `packages/cue/internal/project/issues.go` and `issue_resolution.go`. The retained facade already runs the fail-first evals, so no stub is needed.
- Implementation verification passed with `CGO_ENABLED=0 GOPROXY=off go test -count=1 ./...` and `CGO_ENABLED=0 GOPROXY=off fireweed verify stage-performance`. The full suite exercised the retained facade with offline fixtures, including the earlier CUE-088 overload case that now runs with hosted edit staging. Fireweed reported the existing B02 case-count warnings for CUE-005, CUE-013, CUE-018, and CUE-060.
## Audit

No findings; checked CUE-092, CUE-093, CUE-094
## Provenance

- evals 2026-12-22T16:19:46.804792Z agent=manual fireweed=0.3.1 playbook=5e05bacdae954379b468564c11429c5532016e26a7afbcd418f9bdb9441e151c tests=632 failing=16 passing=611
- audit 2026-12-22T16:20:14.138971Z agent=codex fireweed=0.3.1 playbook=af82dfbbb21a41a13c693f48de95ff7540e3b1a20f18c8f6a1a65e0106b7dc96 tests=0 failing=0 passing=0
- impl 2026-12-22T16:36:20.364155Z agent=manual fireweed=0.3.1 playbook=5f856d6bcab308b9ff1a8a7c03b9d2547744112aba81dd30dea8f61ec8062b03 tests=632 failing=0 passing=630

