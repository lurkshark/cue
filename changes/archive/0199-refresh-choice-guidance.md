---
fixes:
    - CUE-636
    - CUE-640
    - CUE-641
module: cue
phase: applied
run: 20270101T224005-8b9fb7dc345d016648a5289e
---

## Motivation

A producer has chosen a saved change, but the next session asks for the same decision again. Repeating it fails as stale. The director cannot tell from the task list that the change can already be applied.

## Interface

Use outstanding requirements when ranking waiting changes in `cue next` and `project.status()`. Evaluate the producer's choice under the current policy, including a qualifying `revise`, as `cue apply` does. Keep any remaining generation permissions visible. Preserve the original preview and decision history.

Once the choice is satisfied, stop asking for it and counting it as outstanding. For that change's own scope, point to applying it with a reason if it is ready. A choice for a different change must never clear this one.

## Added

## Modified

## Removed

## Decisions

## Notes

At `395386e`, select a take, switch to consultative and preview a rename of its speaking voice. Follow `cue next CHANGE` to report `choose` with a reason. Both `cue next CHANGE` and `cue next scene:01` still suggest the same choice with the same revision. Replaying it gives `STALE_DECISION`, while direct `cue apply CHANGE --reason TEXT` succeeds.

Check the pending list, task priority and `open` across processes before and after the decision. Also exercise a policy change that introduces a new choice requirement after the preview, and a change with both a producer choice and a reference permission.

The five focused offline evals compiled and failed against the pre-implementation code with CGO disabled. CUE-636 repeated the choice instead of promoting the issue or offering apply, and counted an extra open task. CUE-640 omitted the choice introduced by the current policy and kept asking for a choice after a qualifying `revise`, alongside the generation permission. CUE-641 kept the chosen change in the project and scene waiting lists alongside the other pending change and open issue. The stored preview and recorded decision remained intact. Seven existing policy, decision, and guidance evals passed.

The implementation can refresh waiting work and ready-change guidance in `packages/cue/internal/project/work_status.go` and `packages/cue/internal/project/work_guidance.go`, using the saved edits and editorial checks exercised by apply in `saved_changes.go` and `editorial_scope.go`.

The five focused offline evals passed after implementation. They exercised task priority, open counts, policy changes, a producer's qualifying revision request, generation permission, and preserved preview and decision history. `fireweed verify --quick` also passed with CGO disabled and provider keys unset.

## Provenance

- evals 2027-01-01T22:46:16.435911944Z agent=codex-gpt-6-2-sol-high delivery=host fireweed=0.3.2 playbook=8166530e0229b7590dd653f9fa89410297de4d1dc86a99a4be123a7c6c8208a6 tests=1153 failing=5 passing=1148
- audit 2027-01-01T22:46:51.540084533Z agent=codex-gpt-6-3-astra-high delivery=host fireweed=0.3.2 playbook=d07165ee60a1dfc33c7fb7539847425d0d782bf03907a858ad0efd72bb5ac5e3 tests=0 failing=0 passing=0
- impl 2027-01-01T22:52:29.292865715Z agent=codex-gpt-6-2-sol-high delivery=host fireweed=0.3.2 playbook=207a5c2f00b27912675d61410b96197c1266336521f13d85cf071b47c901ffad tests=1153 failing=0 passing=1153

## Audit

No findings; checked CUE-636, CUE-640, CUE-641
