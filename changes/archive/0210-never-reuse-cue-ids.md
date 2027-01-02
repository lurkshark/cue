---
bases:
    CUE-432: 7a0dabb0
module: cue
phase: applied
run: 20270102T011516-41924e0e5788d926048bf749
---

## Motivation

A writer replaces a bell with a gunshot in the script. Cue gives the gunshot the bell's old ID, and with it the bell's recording. The scene reports that the gunshot is recorded, and the finished drama plays a bell.

## Interface

An ID that Cue chooses for a cue is always new to the scene. An ID that the writer puts in the text still refers to the earlier cue with that ID, so going back to an earlier script brings back its recordings.

## Added

## Modified

### CUE-432
`scene.set_script(text)` MUST replace the scene's cues. A cue whose ID stays keeps its identity, recordings and anchors when only its words change. A cue without an ID gets one that the scene has never used, not even for a cue that was removed since. `script.text` then shows it.

## Removed

## Decisions

- @spec(CUE-432) Cue IDs assigned by the screenplay parser use the next `cue-N` after every one the scene has used. That includes earlier versions of its script, its takes, marks and placements, and the explicit IDs in the replacement text.

## Removed decisions

- write-scenes: Cue IDs assigned by the screenplay parser use the next available `cue-N` in that scene. The parser reserves the IDs already in the scene and any explicit IDs in the replacement text.

## Notes

Reproduced at `395386e` in a layered scene. Set a script with `[effect bell 400ms]` and no ID, add a take for it and apply. Then set a script with `[effect gunshot 400ms]` in its place. Both get `cue-1`, and the scene reports the gunshot as recorded with the bell's take.

The IDs are assigned in `packages/cue/internal/project/screenplay.go`, which looks only at the scene's current cues. Cover `scene.set_script` and `project.set_script`, a cue removed several versions ago, a cue that was removed in the same run, and a restart between the steps. As a control, set an earlier script that names its IDs and check that its takes are selected again.

Fail-first evidence from `env -u OPENROUTER_API_KEY -u FAL_KEY CGO_ENABLED=0 GOPROXY=off GOSUMDB=off go test ./packages/cue/evals -count=1 -run '^Test_CUE_432_' -v`. All five new evals failed on the unchanged implementation, and the three existing CUE-432 evals passed. Cue assigned the footsteps `cue-1` and reported the bell take usable, then resolved an old placement at 225 ms when an unnamed replacement dialogue line reused its marked ID. After several scene edits and a restart, `project.set_script` returned `cue-1` instead of `cue-10`. Both same-run removal cases returned `cue-1` instead of `cue-2`. The parser assigned `cue-1` and `cue-2` around an explicit `cue-17` instead of `cue-18` and `cue-19`. The explicit restoration control selected the original bell take.

The allocation and authoring paths are implementation-writable in `packages/cue/internal/project/screenplay.go` and `packages/cue/internal/project/author_scenes.go`. Working-copy and persisted scene state are also implementation-writable under `packages/cue/internal/project`.

`fireweed verify --quick` passed. All eight CUE-432 evals passed. Additional public command checks confirmed that a mark added after preview makes the earlier allocation stale and that a saved take's script, a removed placement anchor, and a cue staged and removed before a scene edit was applied all reserve their IDs.

## Provenance

- evals 2027-01-02T01:21:10.866670595Z agent=codex-gpt-6-2-sol-high delivery=host fireweed=0.3.2 playbook=8166530e0229b7590dd653f9fa89410297de4d1dc86a99a4be123a7c6c8208a6 tests=1232 failing=7 passing=1225
- audit 2027-01-02T01:21:58.692587466Z agent=codex-gpt-6-3-astra-high delivery=host fireweed=0.3.2 playbook=d07165ee60a1dfc33c7fb7539847425d0d782bf03907a858ad0efd72bb5ac5e3 tests=0 failing=0 passing=0
- impl 2027-01-02T01:30:57.326602575Z agent=codex-gpt-6-2-sol-high delivery=host fireweed=0.3.2 playbook=207a5c2f00b27912675d61410b96197c1266336521f13d85cf071b47c901ffad tests=1232 failing=0 passing=1232

## Audit

No findings; checked CUE-432
