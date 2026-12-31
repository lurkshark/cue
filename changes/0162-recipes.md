---
module: cue
---

## Motivation

A script that worked once is worth keeping. A project can hold recipes and libraries, and Cue ships a few. Since a script can only read, compute and save a change, a recipe needs no permissions of its own.

## Interface

- `project.add_library(name, text)`, `project.add_recipe(name, text)`, `project.recipes`.
- `cue run @project/NAME` and `cue run @builtin/NAME` with `--arg` and `--file`.
- `load("project:lib/NAME.star", "function")`.
- `cue help recipes` and `cue help @project/NAME`.

A recipe starts with a `# cue` comment that holds JSON with `api`, `description` and `args`. A library's has `api` only.

## Added

### new:was-cue-144
A recipe MUST declare its description and its arguments, each with a type, an optional default and an optional range. `cue help` shows these without running it. Adding a recipe with an invalid header fails with the field.

### new:was-cue-145
Cue MUST check and convert the arguments of a recipe before it runs, and refuse one that is missing, unknown, repeated or out of range.

### new:was-cue-146
A library MUST only define values and functions. It can load other libraries of the project. A cycle, an unknown library, an operation on the project while loading, or more than 16 libraries or 256 KiB fails.

### new:was-cue-147
A named recipe MUST run the committed version with the committed libraries, and a change records which versions it used. Built-in names can't be replaced by a project.

### new:api-version
A recipe and a library MUST declare the API version they were written for. One that this version of Cue doesn't support fails before it runs, and the error names both versions.

## Modified

## Removed

## Decisions

- A named recipe run reads the recipe and its pinned libraries from the same snapshot as the project state it starts from.

- Imported libraries can total 256 KiB, counting each distinct file once, with up to 128 nested imports.

## Notes
