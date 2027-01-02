---
fixes:
    - CUE-393
    - CUE-435
module: cue
phase: applied
run: 20270101T225231-ad59ad7c7413ec5a0e8867e0
---

## Motivation

A director checks one scene's status before proposing a title for it. Work on a different scene then invalidates the preview even when every fact in the requested status is unchanged. This makes scene-by-scene scripts interfere with one another.

## Interface

An inspection through `project.status(ref="scene:01")` depends on that scene and the relevant facts contributing to its status. An unrelated saved change or commit elsewhere must leave a scene-local preview applicable. Keep normal conflict checks on the scene and on dependencies the script reads explicitly, including membership and order when it asks for `project.changes` or loops over `project.scenes`.

## Added

## Modified

## Removed

## Decisions

## Notes

At `395386e`, use two active scenes and save this preview.

```python
report(project.status(ref="scene:01"))
project.scene("01").set_title("Revised opening")
```

In a second process preview and apply a title edit to scene 02. The value of `project.status(ref="scene:01")` is identical before and after that edit. Applying the first preview fails with `STALE_CHANGE` and `changed` containing only `changes`. Reading `project.scene("01").status` instead allows the same edit.

Check that both titles survive in either commit order. Include a conflicting edit to scene 01 and an explicit collection read as controls. Keep the exceptions for heard reports, notes and spending.

Focused baseline verification with `CGO_ENABLED=0 go test ./packages/cue/evals -run 'Test_CUE_(393|435)_' -count=1 -v` reproduced `STALE_CHANGE` with `changed: ["changes"]` after saving the unrelated title and in both title commit orders. Adding, retiring or reordering other scenes also left the inspected status unchanged and failed with `changed: ["changes", "scenes"]`. The inspected-scene conflict, in-scope waiting work, explicit collection reads and heard-report, note and spending exceptions passed.

The status inspection and saved dependency handling can be updated in `packages/cue/internal/project/work_status.go`, `change_run.go` and `saved_changes.go`. The public interface is already available to the evals.

Scene status records pending changes that could require action for the inspected scene. Applied, retired and expired changes leave that dependency, and candidates from the preview's own run are excluded when it is applied.

Focused verification with `CGO_ENABLED=0 go test ./packages/cue/evals -run 'Test_CUE_(393|435|640|641)_' -count=1` passed. The checks cover unrelated saved changes and scene membership, both commit orders, in-scope waiting work, explicit collection reads and the heard-report, note and spending exceptions.

`CGO_ENABLED=0 fireweed verify --quick` passed with eval-count warnings.

## Provenance

- evals 2027-01-01T22:58:30.615349253Z agent=codex-gpt-6-2-sol-high delivery=host fireweed=0.3.2 playbook=8166530e0229b7590dd653f9fa89410297de4d1dc86a99a4be123a7c6c8208a6 tests=1165 failing=8 passing=1157
- audit 2027-01-01T22:59:02.671749001Z agent=codex-gpt-6-3-astra-high delivery=host fireweed=0.3.2 playbook=d07165ee60a1dfc33c7fb7539847425d0d782bf03907a858ad0efd72bb5ac5e3 tests=0 failing=0 passing=0
- impl 2027-01-01T23:07:56.368274156Z agent=codex-gpt-6-2-sol-high delivery=host fireweed=0.3.2 playbook=207a5c2f00b27912675d61410b96197c1266336521f13d85cf071b47c901ffad tests=1165 failing=0 passing=1165

## Audit

No findings; checked CUE-393, CUE-435
