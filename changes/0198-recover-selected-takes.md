---
fixes:
    - CUE-635
    - CUE-640
module: cue
phase: impl
run: 20270101T222733-ec84189603600197fca52385
---

## Motivation

After a selected recording is damaged, Cue repeatedly asks the director to import a new one. Each import succeeds but leaves the damaged take selected. A director following the instructions can accumulate alternatives without ever reaching a playable scene.

## Interface

Distinguish a missing selection from a selected take whose bytes are unavailable. Identify the affected take and job in `project.status` and lead the director to restore the original or explicitly select a usable alternative. When a new recording is needed, guide the director through selection after import. Preserve the prior take, the choice of replacement and the normal authority checks. A later import alone must never silently switch the selection.

## Added

## Modified

## Removed

## Decisions

## Notes

In an isolated copy with one selected `performance`, damage its stored WAV. At `395386e`, `cue check scene:01` reports `damaged`. Follow `cue next scene:01` with a distinct valid recording and a new take ID and apply the preview. `scene.selected_takes` still names the damaged take, and `cue next` repeats the same `add_take` task.

Exercise missing bytes as well as changed bytes. With an intact alternative already present, follow the guidance to a usable selection without another import. Check the resulting selection and playback in a new process. Retain the ordinary first-import path for a job without a selection.

Focused fail-first verification with CGO disabled and provider keys unset reached both regressions. CUE-635 repeated the import task after a replacement had been saved and when two alternatives were already retained. The first-import case passed, including playback in a new process. CUE-640 reported both jobs as `missing_recording` and omitted `take:original` from project-wide and scoped status for changed and missing bytes.

The status classification and recovery guidance can be changed in `packages/cue/internal/project/work_status.go` and `packages/cue/internal/project/work_guidance.go`.
## Provenance

- evals 2027-01-01T22:33:45.186872122Z agent=codex-gpt-6-2-sol-high delivery=host fireweed=0.3.2 playbook=8166530e0229b7590dd653f9fa89410297de4d1dc86a99a4be123a7c6c8208a6 tests=1148 failing=6 passing=1142
- audit 2027-01-01T22:34:20.069331302Z agent=codex-gpt-6-3-astra-high delivery=host fireweed=0.3.2 playbook=d07165ee60a1dfc33c7fb7539847425d0d782bf03907a858ad0efd72bb5ac5e3 tests=0 failing=0 passing=0

## Audit

No findings; checked CUE-635, CUE-640
