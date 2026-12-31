---
module: cue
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

### new:was-cue-004
`project.add_source(id, text)` MUST store the exact text, including line endings and Unicode, and `project.source(id).text` returns it after the original file is gone. Text in a source is never run.

### new:was-cue-005
Adding the same text under the same ID again MUST stage nothing. Different text under an existing ID fails with `SOURCE_EXISTS`, and an empty text or an invalid ID fails too. `project.sources` keeps the order in which sources were added.

### new:was-cue-144
A recipe MUST declare its description and its arguments, each with a type, an optional default and an optional range. `cue help` shows these without running it. Adding a recipe with an invalid header fails with the field.

### new:was-cue-145
Cue MUST check and convert the arguments of a recipe before it runs, and refuse one that is missing, unknown, repeated or out of range.

### new:was-cue-146
A library MUST only define values and functions. It can load other libraries of the project. A cycle, an unknown library, an operation on the project while loading, or more than 16 libraries or 256 KiB fails.

### new:was-cue-147
A named recipe MUST run the committed version with the committed libraries, and a change records which versions it used. Built-in names can't be replaced by a project. Adding a recipe or library under a name the project already uses replaces it for later runs.

### new:named-files
`--file NAME=PATH` MUST give the script that file as `files["NAME"]`, with the path taken from the caller's directory. No other file can be read. `args["NAME"]` holds each `--arg` value as text.

### new:file-kept-by-change
A change MUST keep the bytes of the files that its edits use. Changing or deleting a file after the run doesn't affect `cue apply`.

### new:file-errors
A missing or unreadable file MUST fail before the script starts. Reading `.text` from a file that isn't UTF-8, or `.json` from invalid JSON, fails with a different code for each and names the file. A repeated name fails with `USAGE`.

### new:files-without-project
`cue eval` and `cue run` with `--file` MUST work outside a project. There, using `project` fails with `NO_PROJECT`.

### new:api-version
A recipe and a library MUST declare the API version they were written for. One that this version of Cue doesn't support fails before it runs, and the error names both versions.

## Modified

## Removed

## Decisions

- A named recipe run reads the recipe and its pinned libraries from the same snapshot as the project state it starts from.

- Imported libraries can total 256 KiB, counting each distinct file once, with up to 128 nested imports.

## Notes
