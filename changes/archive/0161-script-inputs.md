---
module: cue
phase: applied
run: 20261231T223709-a7f85ced550eb8838de30087
---

## Motivation

Bringing a story, a recording or a sound into a project takes a different command for each kind of file, and a script can't read files at all. In the design a script reads the files and arguments that the command line names. A script that worked once is worth keeping, so a project can also hold recipes and libraries, and Cue ships a few. A script can only read, compute and save a change, so a recipe needs no permissions of its own.

## Interface

- `cue run` and `cue eval` accept `--file NAME=PATH` and `--arg NAME=VALUE`, each more than once.
- Scripts get `files["NAME"].text` and `.json`, and `args["NAME"]`.
- `project.add_source(id, text)`, `project.sources` and `project.source(id)`.

- `project.add_library(name, text)`, `project.add_recipe(name, text)`, `project.recipes`.
- `cue run @project/NAME` and `cue run @builtin/NAME` with `--arg` and `--file`.
- `load("project:lib/NAME.star", "function")`.
- `cue help recipes` and `cue help @project/NAME`.

A recipe starts with a `# cue` comment that holds JSON with `api`, `description` and `args`. A library's has `api` only.

## Added

### CUE-406
`project.add_source(id, text)` MUST store the exact text, including line endings and Unicode, and `project.source(id).text` returns it after the original file is gone. Text in a source is never run.

### CUE-407
Adding the same text under the same ID again MUST stage nothing. Different text under an existing ID fails with `SOURCE_EXISTS`, and an empty text or an invalid ID fails too. `project.sources` keeps the order in which sources were added.

### CUE-408
A recipe MUST declare its description and its arguments, each with a type, an optional default and an optional range. `cue help` shows these without running it. Adding a recipe with an invalid header fails with the field.

### CUE-409
Cue MUST check and convert the arguments of a recipe before it runs, and refuse one that is missing, unknown, repeated or out of range.

### CUE-410
A library MUST only define values and functions. It can load other libraries of the project. A cycle, an unknown library, an operation on the project while loading, or more than 16 libraries or 256 KiB fails.

### CUE-411
A named recipe MUST run the committed version with the committed libraries, and a change records which versions it used. Built-in names can't be replaced by a project. Adding a recipe or library under a name the project already uses replaces it for later runs.

### CUE-412
`--file NAME=PATH` MUST give the script that file as `files["NAME"]`, with the path taken from the caller's directory. No other file can be read. `args["NAME"]` holds each `--arg` value as text.

### CUE-413
A change MUST keep the bytes of the files that its edits use. Changing or deleting a file after the run doesn't affect `cue apply`.

### CUE-414
A missing or unreadable file MUST fail before the script starts. Reading `.text` from a file that isn't UTF-8, or `.json` from invalid JSON, fails with a different code for each and names the file. A repeated name fails with `USAGE`.

### CUE-415
`cue eval` and `cue run` with `--file` MUST work outside a project. There, using `project` fails with `NO_PROJECT`.

### CUE-416
A recipe and a library MUST declare the API version they were written for. One that this version of Cue doesn't support fails before it runs, and the error names both versions.

## Modified

## Removed

## Decisions

- A named recipe run reads the recipe and its pinned libraries from the same snapshot as the project state it starts from.

- Imported libraries can total 256 KiB, counting each distinct file once, with up to 128 nested imports.

- `@builtin/import-story` imports `--file story=PATH` as a project source under the string ID supplied by `--arg id=ID`.

- Named input files share a default 16 MiB byte ceiling. A saved run retains the original bytes of each named file read through its text or JSON property.

## Notes

- With `CGO_ENABLED=0` and provider keys unset, `go test ./packages/cue/evals -run '^Test_CUE_(386|40[6-9]|41[0-6])_' -count=1 -v` compiled and failed all 19 new top-level evals across CUE-406 through CUE-416. The baseline rejects named file flags and lacks the source, recipe and library operations. The CUE-386 ambient-access eval passed. `Test_CUE_386_NamedFileAccessDoesNotReadItsSiblings` skipped on the baseline and is due when `script-inputs` is implemented.
- The earlier CUE-384 through CUE-405 scripting evals passed with `go test ./packages/cue/evals -run '^Test_CUE_(38[4-9]|39[0-9]|40[0-5])_' -count=1` in the same environment.
- The evals call the public Cue command boundary. Implementation can extend argument handling and routing under `internal/command`, script bindings and help under `internal/scripthost`, and staged source, recipe, library and receipt storage under `internal/project`.
- The catalog format is now 8. Sources, registered programs and title edits in one saved change share a single content revision.
- With CGO disabled and provider keys unset, the focused CUE-386 and CUE-406 through CUE-416 evals passed, including the previously skipped named-file isolation check.

## Provenance

- evals 2026-12-31T22:45:27.56006519Z agent=codex-gpt-6-2-sol-high delivery=host fireweed=0.3.2 playbook=8166530e0229b7590dd653f9fa89410297de4d1dc86a99a4be123a7c6c8208a6 tests=210 failing=38 passing=160
- audit 2026-12-31T22:45:49.902663385Z agent=codex-gpt-6-3-astra-high delivery=host fireweed=0.3.2 playbook=d07165ee60a1dfc33c7fb7539847425d0d782bf03907a858ad0efd72bb5ac5e3 tests=0 failing=0 passing=0
- impl 2026-12-31T22:59:46.5195476Z agent=codex-gpt-6-2-sol-high delivery=host fireweed=0.3.2 playbook=207a5c2f00b27912675d61410b96197c1266336521f13d85cf071b47c901ffad tests=225 failing=0 passing=214

## Audit

No findings; checked CUE-406, CUE-407, CUE-408, CUE-409, CUE-410, CUE-411, CUE-412, CUE-413, CUE-414, CUE-415, CUE-416
