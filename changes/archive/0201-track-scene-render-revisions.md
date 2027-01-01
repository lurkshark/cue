---
fixes:
    - CUE-637
    - CUE-640
module: cue
phase: applied
run: 20270101T230758-4b4902bd4334feccd087c106
---

## Motivation

A director returning to a revised script sees the old recording labeled current. Cue even labels a scene render current after that scene has been retired. The last playable audio is useful, but the director needs to know which version it represents.

## Interface

Compare an individual scene render with its scene in the requested view. A subsequent dialogue change or retirement makes the retained result out of date and identifies the scene in `changed_scenes`, even when the selected audio bytes are unchanged. Keep the old audio playable. Skip retired scenes as work items.

Show the change in working `project.status()` during the preview and in `cue next` after applying. Leave `project.base` at the committed view. An unrelated scene edit alone must not invalidate a scene-scoped result.

## Added

## Modified

## Removed

## Decisions

A scene render has a distinct retained reference for each scene document revision, even when those renders share the same WAV digest. Retained receipts that stored the project revision derive their scene document revision from the original project snapshot.

## Notes

At `395386e`, import a take, render the program and then `cue render scene:01` so the individual render is newest. Change the words of an existing line without changing the selected take. The staged production status and the subsequent project and scene `next` responses all show `current: true` without `changed_scenes`. Retire scene 01 and the project response still shows the same render as current.

Test the returned playback arguments in another process. Include a fresh scene render after revision and an unchanged program render as controls.

On `aea7732`, `CGO_ENABLED=0 go test ./packages/cue/evals -run 'Test_CUE_(637|640)_' -count=1 -v` reproduced both IDs. `Test_CUE_637_NextTracksSceneRenderRevisions` got `current: true` and no `changed_scenes` after committing the dialogue edit at both scopes and after retirement at project scope. `Test_CUE_640_StatusTracksSceneRenderRevisionsInTheRequestedView` got the same incorrect values in the corresponding working previews. Playback worked in a separate process, and the committed base, unrelated edit, fresh render and unchanged program controls passed. Existing evals for both IDs passed.

The CUE-637 and CUE-640 evals pass with the scene revision comparison. Supplemental checks passed for direct retired-scene status and next, playback of the original reference after re-rendering the same audio for a revised script, and freshness and playback of a receipt in the older format.

`CGO_ENABLED=0 fireweed verify --quick` passed with eval count warnings.

The implementation can update the scene render receipt and identity in `packages/cue/internal/project/script_renders.go` and `packages/cue/internal/project/scene_render.go`, and classify retained output for both public paths in `packages/cue/internal/project/work_delivery.go` and `packages/cue/internal/project/work_status.go`.
## Provenance

- evals 2027-01-01T23:13:09.83934351Z agent=codex-gpt-6-2-sol-high delivery=host fireweed=0.3.2 playbook=8166530e0229b7590dd653f9fa89410297de4d1dc86a99a4be123a7c6c8208a6 tests=1171 failing=5 passing=1166
- audit 2027-01-01T23:14:05.680679039Z agent=codex-gpt-6-3-astra-high delivery=host fireweed=0.3.2 playbook=d07165ee60a1dfc33c7fb7539847425d0d782bf03907a858ad0efd72bb5ac5e3 tests=0 failing=0 passing=0
- impl 2027-01-01T23:21:30.855341877Z agent=codex-gpt-6-2-sol-high delivery=host fireweed=0.3.2 playbook=207a5c2f00b27912675d61410b96197c1266336521f13d85cf071b47c901ffad tests=1171 failing=0 passing=1171

## Audit

No findings; checked CUE-637, CUE-640
