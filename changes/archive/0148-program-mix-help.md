---
module: cue
phase: applied
run: 20261231T002624-ad401e0eae1d8bdef12c3296
---

## Motivation

The 27-scene production checked its spacing in Cue, then added scene gain, fades, music and a closing tail in an external tool. Cue can already do all of that in a script. Its help makes this hard to find: `cue api Program` says that a sound can be placed relative to a chapter, but no help lists the fields for it, and the errors for a wrong guess point elsewhere. An agent that has a gap plan should be led to the script that finishes the mix.

The same director repeatedly cut down a 43 KB `cue status` to find the unfinished scenes and the budget, sometimes with `head -c`, which can drop an error. A short script query already answers that.

## Interface

No new commands or fields. This covers `cue api Program`, `cue help program`, `cue help assemble`, `cue help status`, `cue api project.status`, two error hints and one `next` task.

## Added

### CUE-347
`cue api Program.set_edit` MUST list every field that a program placement and a transition accept, with units, and say which are required. It says that `at_ms` is an absolute time and that `chapter` with a signed `offset_ms` counts from the chapter's start. Its example places one sound that leads into a chapter and is runnable in a project with the documented recordings.

### CUE-348
The same help MUST say that a dry pin is the chapter's `dry_digest` from `cue program --check`, and that a scene edit has to be applied before its new digest can be read there.

### CUE-349
`cue help program` MUST say that a JSON plan sets only the gaps, and that scene levels, fades, music and a closing sound go into a script. It names `cue help assemble` in the same place.

### CUE-350
When a JSON plan contains a key that only a script can set, or an unknown key, the hint of `INVALID_PROGRAM_PLAN` MUST name the plan's two fields and `cue help assemble`. When a placement in a program edit is rejected, the hint of `INVALID_PLACEMENT` names `cue api Program.set_edit`. A rejected scene placement still names `cue api Scene.place`.

### CUE-351
`cue help assemble` MUST mention music under a scene change, a closing sound that extends the program past the last scene, and a silent tail, and say how each is done. For a silent tail, the closing sound's file ends in silence.

### CUE-352
When `next` leads to the first program render, its `task` MUST say to add any scene levels, fades and music first, and `learn` includes `assemble`. `next_args` stays the same.

### CUE-353
`cue help status` and `cue api project.status` MUST each give one `cue eval` example that returns the scenes that aren't recorded yet, the budget and the jobs whose charge is unsettled. It works as written in any project, returns empty lists when there is nothing to report, and its output doesn't grow with finished scenes or settled jobs.

## Modified

## Removed

## Decisions

- program-mix-help: The JSON plan stays limited to gaps. One place for the rest of the mix keeps its preview, history and undo the same for every edit.

- program-mix-help: There is no compact mode for `status`. A script query returns only what the caller asks for, and a new mode would need its own rules for what to leave out.

## Notes

From issues #51 and #40. The mix in #51 was rebuilt in a two-scene project to check that it can be done. A script set a scene's gain and end fade. After that was applied, a second script set the gap, music leading into scene 02 and a closing sound with a silent end. The preview, the applied script and `check program --loudness -16 --true-peak -1.5` gave the same master.

The fields are read in `parseProgramEdit` in `project/program_edit.go`. The help for `Program` is in `hosted/registry.go`, the hints are in `entry/run.go`, and the task is in `productionAction` in `entry/resume.go`.

If change 0147 is implemented first, the field list includes its `anchor`.

The public CLI evals are in `packages/cue/evals/program_mix_help_test.go`. The focused baseline run used `env -u OPENROUTER_API_KEY -u FAL_KEY CGO_ENABLED=0 GOPROXY=off GOSUMDB=off go test -mod=readonly -count=1 -run '^Test_CUE_(34[7-9]|35[0-3])_' -v ./packages/cue/evals` and exited 1. CUE-347 lacked fields and its example placed no sound. CUE-348 lacked the check command and apply guidance. CUE-349 lacked the script direction and CUE-351 lacked the music and silent tail guidance. CUE-350 returned the expected error codes and subjects. The two plan hints omitted the accepted fields and assembly help, and both program placement errors pointed to scene placement. The scene placement control kept its expected hint. CUE-352 reached the first-render action, whose exact arguments successfully rendered, and lacked the mix instructions and assembly topic. CUE-353 found no compact query in either help surface.

A temporary Go overlay supplied working lead-in and compact query examples to the eval fixtures. Those controls passed with the two selected synthetic performances and bell, and with an empty project, mixed scene readiness, positive unsettled holds, and both a zero and nonzero settled charge. The billing fixture used an injected offline transport. The overlay was kept outside the repository.

The API help and examples are writable in `packages/cue/internal/hosted/registry.go`. The CLI topic help and walkthrough are in `packages/cue/internal/entry/help.go` and `packages/cue/internal/entry/workflow_help.go`. The JSON plan command and error conversion are in `packages/cue/internal/entry/program.go` and `packages/cue/internal/entry/run.go`. Script error conversion is in `packages/cue/internal/entry/hosted.go`. Program placement can fail in `packages/cue/internal/project/program_edit.go` during parsing or in `packages/cue/internal/project/program.go` during timeline resolution. The first-render handoff is in `packages/cue/internal/entry/resume.go`.
## Audit

No findings; checked CUE-347, CUE-348, CUE-349, CUE-350, CUE-351, CUE-352, CUE-353
## Provenance

- evals 2026-12-31T00:37:00.001361213Z agent=manual fireweed=0.3.2 playbook=8166530e0229b7590dd653f9fa89410297de4d1dc86a99a4be123a7c6c8208a6 tests=1782 failing=9 passing=1773
- audit 2026-12-31T00:37:27.230794477Z agent=manual fireweed=0.3.2 playbook=d07165ee60a1dfc33c7fb7539847425d0d782bf03907a858ad0efd72bb5ac5e3 tests=0 failing=0 passing=0
- impl 2026-12-31T00:44:00.236460132Z agent=manual fireweed=0.3.2 playbook=207a5c2f00b27912675d61410b96197c1266336521f13d85cf071b47c901ffad tests=1782 failing=0 passing=1782

