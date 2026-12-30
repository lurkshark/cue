---
module: cue
---

## Motivation

A director finished a whole production without finding Cue's scripting, and wrote eight Python scripts instead. Root help now points to it, but the director also used `cue help workflows` and `cue next`. The workflow guide links only to two specific example scripts. The help topics for `review` and `listen`, which `next` recommends, don't mention the built-in script that plays the joins of an edit. `cue api recipes` doesn't list that script either, and fails outside a project.

## Interface

- `builtin` in the result of `api recipes`, with the `ref` and `description` of each built-in recipe.
- `api recipes` and `api libraries` also work outside a project. There they return `guidance` and no project identity.

## Added

### new:workflows-scripting

`cue help workflows` MUST say that a task covering many scenes, or one that will be repeated, can be a script. It names `cue eval` for questions, `cue run` for previews and edits, and `cue api` for the operations. It says that a script can't place an order, grant spending or permission, or approve work.

### new:joins-in-help

`cue help review` and `cue help listen` MUST each name `cue run @builtin/review-joins --arg scene=01` as the way to hear every join in a scene's saved edit. They say that it needs a scene with a saved edit, and that it plays nothing when that edit has no joins.

### new:list-builtin-recipes

`cue api recipes` MUST list every built-in recipe in `builtin`, inside and outside a project. `recipes` still holds only the recipes that the project has registered.

### new:recipe-lists-without-project

When no project is found and `--project` isn't given, `cue api recipes` and `cue api libraries` MUST succeed with an empty `recipes` or `libraries` list. `guidance` says that these belong to a project and how to list them for one. With `--project`, or in a project that can't be opened, both fail as they do now.

## Modified

## Removed

## Decisions

- find-scripting: Built-in recipes have their own field, so a script that reads `recipes` still gets only the project's own.

## Notes

The rest of issue #27, apart from its table of tasks, modes and limits. `cue api` already lists the operations.

Help is in `entry/help.go`. `recipeCommand` in `entry/recipes.go` returns the lists, and `strategyCommand` in `entry/strategy.go` already handles a missing project this way. The description of `review-joins` is in the header of its source in `entry/builtin_recipes.go`. Read it from there, so that the two can't differ.
