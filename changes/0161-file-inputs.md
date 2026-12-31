---
module: cue
---

## Motivation

Bringing a story, a recording or a sound into a project takes a different command for each kind of file, and a script can't read files at all. In the design a script reads the files that the command line names.

## Interface

- `cue run` and `cue eval` accept `--file NAME=PATH` and `--arg NAME=VALUE`, each more than once.
- Scripts get `files["NAME"].text` and `.json`, and `args["NAME"]`.
- `project.add_source(id, text)`, `project.sources` and `project.source(id)`.

## Added

### new:was-cue-004
`project.add_source(id, text)` MUST store the exact text, including line endings and Unicode, and `project.source(id).text` returns it after the original file is gone. Text in a source is never run.

### new:was-cue-005
Adding the same text under the same ID again MUST stage nothing. Different text under an existing ID fails with `SOURCE_EXISTS`, and an empty text or an invalid ID fails too. `project.sources` keeps the order in which sources were added.

### new:named-files
`--file NAME=PATH` MUST give the script that file as `files["NAME"]`, with the path taken from the caller's directory. No other file can be read. `args["NAME"]` holds each `--arg` value as text.

### new:file-kept-by-change
A change MUST keep the bytes of the files that its edits use. Changing or deleting a file after the run doesn't affect `cue apply`.

### new:file-errors
A missing or unreadable file MUST fail before the script starts. Reading `.text` from a file that isn't UTF-8, or `.json` from invalid JSON, fails with a different code for each and names the file. A repeated name fails with `USAGE`.

### new:files-without-project
`cue eval` and `cue run` with `--file` MUST work outside a project. There, using `project` fails with `NO_PROJECT`.

## Modified

## Removed

## Decisions

## Notes
