---
audit_rounds: 1
module: cue
phase: applied
run: 20261222T230416-87bbc6678267ec055c09cf66
---

## Motivation

After Tower was approved, 51 component decisions were still separate. A new director needs playable evidence first.

## Interface

cue next, status, decide delivery:ID TOKEN approve|revise, review delivery:ID and compare --term TEXT --delivery --at ...

Use the retained cue.Run or cue.RunWith boundary. See cue-design.md §§ 6–9.

## Added

### CUE-141
Cue MUST lead with the current playable delivery, first listen action, pending decisions, open issues, verified fixes and reusable recordings even when script approvals are pending. If edited, report the last playable version as stale with affected chapters and reasons. If damaged, identify the failure and offer an intact alternative or rebuild. No implicit render.

### CUE-142
Cue MUST record a human program decision against exact revision and media identity. A change creates a new unapproved target while preserving the older decision. Neither program acceptance nor verification may change component approvals. Support reopening a prior decision with a reason.

### CUE-143
Delivery review MUST page through the complete long master and transitions. Term playback MUST use confirmed output mappings or explicit current chapter offsets. Never silently transfer source ranges through deletions. Preserve listening coverage by exact stage and identity.

## Modified

## Removed

## Decisions

- `next` and `status` expose the saved master under `delivery` with `ref`, `digest`, `input_revision`, `duration_ms`, `stale` and runnable `listen_args`. The `next_args` field opens the first listen action in `next`.
- An unpublished committed master has a delivery review and decision reference without a publication event.
- The handoff keeps `approvals`, `open_issues` and `issue_outcomes` in their existing shapes and reports available named takes under `reusable_recordings` using their catalog fields.
- A stale delivery gives scene references and reasons in `affected_chapters`. A failed media check reports the delivery reference, code and recovery hint in `delivery_diagnostic`.
- Program decisions use the existing token and rationale conventions. `--actor producer` records the producer's reported choice with `agent_reported` attribution. `revise` reopens the decision, and `history delivery:ID` records the delivery's `input_revision` and WAV `digest` on each event.
- Delivery review uses stage `delivery` on the `program` clock and the existing compact pages with intersecting transitions in program frames. Project status includes delivery listening coverage in `review`, and `history delivery:ID` retains heard intervals under `observations`.
- `compare --term TEXT --delivery` uses the current saved delivery, and reel index source frames are absolute on the master. An intact confirmed line mapping is eligible for playback and a partially removed mapping needs fresh offsets.
- `--at SCENE:CUE:START_MS:END_MS` takes current chapter-local bounds. An explicit range outside its chapter returns `INVALID_TERM_SELECTOR` for the affected cue.

- A saved program keeps its delivery reference when it is published. When a committed program repair has a pending recheck, `next_args` opens that exact verification window and `delivery.listen_args` opens the saved master for review.
- A render saves confirmed chapter ranges with its receipt. For earlier receipts without that evidence, term playback uses explicit chapter offsets, and a changed revision with untracked inputs is reported conservatively as stale.

## Notes

- The public-boundary evals use synthetic PCM, the injected clock and offline transport. They cover a pending script handoff with an open issue and a verified repair, stale and corrupt master recovery, producer decisions and reopening, separate decisions for identical WAV bytes, long review with a transition and fractional tail, and confirmed, deleted and manual term timing.
- `CGO_ENABLED=0 GOPROXY=off go test ./packages/cue/evals -run '^Test_CUE_(141|142|143)_' -count=1` compiled and all six new evals failed at runtime. CUE-141 reached the absent playable handoff and corruption diagnostic. CUE-142 reached the absent approval target and `INVALID_DECISION_TARGET` for a registered delivery. CUE-143 reached `INVALID_TAKE_ID` for delivery review and `USAGE` for `--delivery`.
- `CGO_ENABLED=0 GOPROXY=off fireweed verify delivery-handoff` passed the evals phase. It reported existing B02 case-count warnings for CUE-005, CUE-013, CUE-018, CUE-060 and CUE-117.
- Implementation can extend the writable `packages/cue/internal/entry/run.go`, `decide.go`, `review.go`, `compare_term.go` and `help.go`. Project integration can use the writable `packages/cue/internal/project/delivery.go`, `program_artifact.go`, `review_ledger.go`, `review.go`, `review_audio.go` and `term_comparison.go` for existing retained media, transactions, review and reel paths. The public facade compiles without a stub.
- The CUE-142 audit follow-up compares component approval states, tokens, and blockers against the baseline in the same `status` response that reports the delivery approved, before reopening it. The offline targeted rerun compiled and all six evals failed on the missing delivery behavior. The new assertion awaits implementation of delivery approval.
- The audit follow-up passed `CGO_ENABLED=0 GOPROXY=off fireweed verify delivery-handoff` for the evals phase with the same five B02 case-count warnings.

- The first implementation verification found that the delivery page displaced the existing CUE-136 verification window in `next`. The command now preserves the exact committed program recheck action while exposing the saved master in the same handoff.
- `CGO_ENABLED=0 GOPROXY=off go test ./packages/cue/evals -run '^Test_CUE_(136|141|142|143)_' -count=1` passed after the repair. It used the checked-in offline fixtures and the retained command boundary.
- `CGO_ENABLED=0 GOPROXY=off fireweed verify delivery-handoff` passed the implementation phase with the existing B02 case-count warnings for CUE-005, CUE-013, CUE-018, CUE-060 and CUE-117.

## Audit

No findings; checked CUE-141, CUE-142, CUE-143
## Provenance

- evals 2026-12-22T23:15:47.310485Z agent=manual fireweed=0.3.1 playbook=5e05bacdae954379b468564c11429c5532016e26a7afbcd418f9bdb9441e151c tests=932 failing=9 passing=923
- audit 2026-12-22T23:16:17.855199Z agent=manual fireweed=0.3.1 playbook=af82dfbbb21a41a13c693f48de95ff7540e3b1a20f18c8f6a1a65e0106b7dc96 tests=0 failing=0 passing=0
- evals 2026-12-22T23:19:52.825238Z agent=manual fireweed=0.3.1 playbook=5e05bacdae954379b468564c11429c5532016e26a7afbcd418f9bdb9441e151c tests=932 failing=9 passing=923
- audit 2026-12-22T23:20:15.668994Z agent=manual fireweed=0.3.1 playbook=af82dfbbb21a41a13c693f48de95ff7540e3b1a20f18c8f6a1a65e0106b7dc96 tests=0 failing=0 passing=0
- impl 2026-12-22T23:30:43.730518Z agent=manual fireweed=0.3.1 playbook=5f856d6bcab308b9ff1a8a7c03b9d2547744112aba81dd30dea8f61ec8062b03 tests=932 failing=0 passing=932

