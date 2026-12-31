---
module: cue
phase: applied
run: 20261231T015139-96e29b934b3e8fdbc33b0342
---

## Motivation

A director finished a whole production without finding Cue's scripting, and wrote eight Python scripts instead. Root help now points to it, but the director also used `cue help workflows` and `cue next`. The workflow guide links only to two specific example scripts. The help topics for `review` and `listen`, which `next` recommends, don't mention the built-in script that plays the joins of an edit. `cue api recipes` doesn't list that script either, and fails outside a project.

## Interface

- `builtin` in the result of `api recipes`, with the `ref` and `description` of each built-in recipe.
- `api recipes` and `api libraries` also work outside a project. There they return `guidance` and no project identity.

## Added

### CUE-374

`cue help workflows` MUST say that a task covering many scenes, or one that will be repeated, can be a script. It names `cue eval` for questions, `cue run` for previews and edits, and `cue api` for the operations. It says that a script can't place an order, grant spending or permission, or approve work.

### CUE-375

`cue help review` and `cue help listen` MUST each name `cue run @builtin/review-joins --arg scene=01` as the way to hear every join in a scene's saved edit. They say that it needs a scene with a saved edit, and that it plays nothing when that edit has no joins.

### CUE-376

`cue api recipes` MUST list every built-in recipe in `builtin`, inside and outside a project. `recipes` still holds only the recipes that the project has registered.

### CUE-377

When no project is found and `--project` isn't given, `cue api recipes` and `cue api libraries` MUST succeed with an empty `recipes` or `libraries` list. `guidance` says that these belong to a project and how to list them for one. With `--project`, or in a project that can't be opened, both fail as they do now.

## Modified

## Removed

## Decisions

- find-scripting: Built-in recipes have their own field, so a script that reads `recipes` still gets only the project's own.

## Notes

The rest of issue #27, apart from its table of tasks, modes and limits. `cue api` already lists the operations.

Help is in `entry/help.go`. `recipeCommand` in `entry/recipes.go` returns the lists, and `strategyCommand` in `entry/strategy.go` already handles a missing project this way. The description of `review-joins` is in the header of its source in `entry/builtin_recipes.go`. Read it from there, so that the two can't differ.

The public evals are in `packages/cue/evals/find_scripting_test.go`. Implementation can update `packages/cue/internal/entry/workflow_help.go` for CUE-374, `packages/cue/internal/entry/help.go` for CUE-375, and `packages/cue/internal/entry/recipes.go` and `packages/cue/internal/entry/builtin_recipes.go` for CUE-376 and CUE-377. These files are in the implementation-writable zone.

Fail-first command: `env -u OPENROUTER_API_KEY -u FAL_KEY CGO_ENABLED=0 GOPROXY=off go test -mod=readonly -count=1 -v ./packages/cue/evals -run '^Test_CUE_(147|30[01]|37[4-7])_'`.

- CUE-374 failed because workflow help lacked the scripting use cases, command roles, and authority limits.
- CUE-375 failed because both help topics omitted the join example and empty-join behavior. The saved single-clip and two-join fixtures passed, including retrieval of both join auditions.
- CUE-376 failed because the project catalog omitted `builtin` both before and after registering a competing project recipe. Outside a project, the command returned `NO_PROJECT`.
- CUE-377 failed because both discovery commands returned `NO_PROJECT` during implicit discovery outside a project. Explicit missing and invalid selections, implicit invalid markers, unsupported catalogs, and valid explicit selection passed their controls.

The existing CUE-147, CUE-300, and CUE-301 evals passed in the same offline run.
## Audit

No findings; checked CUE-374, CUE-375, CUE-376, CUE-377
## Provenance

- evals 2026-12-31T01:58:54.746321535Z agent=manual fireweed=0.3.2 playbook=8166530e0229b7590dd653f9fa89410297de4d1dc86a99a4be123a7c6c8208a6 tests=1880 failing=8 passing=1872
- audit 2026-12-31T01:59:19.063965556Z agent=manual fireweed=0.3.2 playbook=d07165ee60a1dfc33c7fb7539847425d0d782bf03907a858ad0efd72bb5ac5e3 tests=0 failing=0 passing=0
- impl 2026-12-31T02:03:51.572969107Z agent=manual fireweed=0.3.2 playbook=207a5c2f00b27912675d61410b96197c1266336521f13d85cf071b47c901ffad tests=1880 failing=0 passing=1880

