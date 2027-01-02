---
fixes:
    - CUE-533
module: cue
phase: applied
run: 20270102T031434-df4599024c2898557b86e7e3
---

## Motivation

An author adds a short scene between two scenes that overlap. The change applies, and from then on every gap, overlap and delivery setting fails with the same message, including the command that is meant to remove the overlap.

## Interface

Two scenes that overlap stay neighbors until the overlap is cleared. `add_scene(after=)`, `restore`, `set_order` and a script text that would separate them fail with `INVALID_PROGRAM`. The message names both scenes and gives the `clear_join` call to run first. Clearing the overlap and adding the scene can be one change.

`program.clear_join(a, b)` also works for two scenes that are no longer neighbors, or of which one is retired.

## Added

### CUE-670
Adding, restoring or moving a scene between two scenes that overlap MUST fail, name both and change nothing. `cue apply` checks this again, so that an overlap applied after the run also stops the change.

### CUE-671
`program.clear_join` MUST remove the gap or overlap stored for two scenes, whether or not they are neighbors or active now. If nothing is stored for them, it stages nothing.

## Modified

## Removed

## Decisions

- @spec(CUE-670) An overlap is never dropped as a side effect of moving scenes, because its length was chosen by ear.

## Notes

Reproduced at `395386e`. Overlap recorded scenes 01 and 02, apply, and run `project.add_scene("04", ..., after="01")`. After that is applied, `set_gap`, `set_delivery` and `clear_join("01", "02")` all fail with "choose two adjacent scenes in program order after 01". `set_order` already refuses the same arrangement.

`validateProgramJoins` in `packages/cue/internal/project/script_program.go` runs on every program edit but not when a scene is added or restored, and `SetProgramJoin` asks for neighbors even to clear.

For `restore`, retire scene 02, overlap 01 with 03, and restore 02. Retiring one of two overlapped scenes stays possible, and restoring it brings the overlap back if they are neighbors again.

Fail-first evidence from `env -u OPENROUTER_API_KEY -u FAL_KEY CGO_ENABLED=0 GOPROXY=off GOSUMDB=off go test ./packages/cue/evals -count=1 -run '^(Test_CUE_(670|671)_|Test_CUE_533_)' -v`:

- CUE-670: The baseline saved insertions that split staged and committed overlaps, and saved a restoration that split a committed overlap. It also applied an insertion previewed before the overlap was committed, changing the revision and scene order. Clearing before inserting and appending a new scene from screenplay text preserved the expected order and timing.
- CUE-533: Reordering across an overlap failed with `INVALID_PROGRAM` but omitted the `clear_join` call. Clearing before reordering and the existing CUE-533 evals passed.
- CUE-671: Clearing a stored overlap with a retired scene failed with `SCENE_NOT_FOUND`. Clearing a stored gap or an absent join for nonneighbors failed with `INVALID_PROGRAM`.

The implementation can address preview in `packages/cue/internal/project/author_scenes.go` and `packages/cue/internal/project/script_program.go`, and apply in `packages/cue/internal/project/saved_changes.go` or `packages/cue/internal/project/script_program_store.go`. The public command facade needs no stub. `project.set_script` appends new scenes and updates existing scenes in place under CUE-434. The screenplay control supplies a new section between existing headings and verifies that the resulting scene appends after the overlap.

The focused CUE-670, CUE-671 and CUE-533 evals passed with the implementation. Additional public command checks passed for saved restorations and reorders that would split an overlap committed after preview. A saved reorder still reported `STALE_CHANGE` after an unrelated gap edit.

## Provenance

- evals 2027-01-02T03:20:35.604391328Z agent=codex-gpt-6-2-sol-high delivery=host fireweed=0.3.2 playbook=8166530e0229b7590dd653f9fa89410297de4d1dc86a99a4be123a7c6c8208a6 tests=1309 failing=10 passing=1299
- audit 2027-01-02T03:21:41.389708152Z agent=codex-gpt-6-3-astra-high delivery=host fireweed=0.3.2 playbook=d07165ee60a1dfc33c7fb7539847425d0d782bf03907a858ad0efd72bb5ac5e3 tests=0 failing=0 passing=0
- impl 2027-01-02T03:31:54.817070545Z agent=codex-gpt-6-2-sol-high delivery=host fireweed=0.3.2 playbook=207a5c2f00b27912675d61410b96197c1266336521f13d85cf071b47c901ffad tests=1309 failing=0 passing=1309

## Audit

No findings; checked CUE-670, CUE-671, CUE-533
