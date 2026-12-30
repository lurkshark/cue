---
module: cue
---

## Motivation

A production has to be rebuilt later from its own files, often on another computer. In a small project that had been moved, the original recording of an unselected take was missing. `check program --audit --cold` reported no findings, and `storage --verify` listed nothing. Only `export` for that take showed the loss. A director needs to learn about a lost recording while a good copy still exists.

## Interface

`storage --verify` also returns `originals`, with:

- `checked`, the number of files checked.
- `problems`, one entry for each missing or damaged file, with its `refs`, `path`, `digest` and `integrity`.
- `guidance`, only when there are problems.

Existing fields stay as they are. `storage` without `--verify` doesn't return `originals`.

## Added

### new:verify-every-original

`storage --verify` MUST check the retained audio of the selected project against its recorded digest. This covers every take, sound, listening sample, generation reference, saved scene edit and saved scene mix, and every recording received for a paid order. It includes audio that the program doesn't use, such as unselected takes and retired scenes. It works offline, in a moved project and in one that has never been saved as a copy.

### new:name-damaged-original

Each entry in `problems` MUST name every reference that uses the file. `path` is relative to the project root. `integrity` is `missing` when the file is absent and `corrupt` when its bytes differ from the digest or can't be read. A file that several references share is checked and listed once. The list is empty when everything matches.

### new:report-all-damage

One damaged file MUST NOT stop the check or hide another. As with damaged recovery objects, the command still succeeds and reports what it found. It doesn't change, create or remove a file.

### new:restore-original

`guidance` MUST say to put the exact original bytes back at `path`, from a backup or another copy of the project. When a verified recovery object has the same digest, it also names `storage --export`, which writes that object to a new file to copy from. After the file is restored, the entry is gone from the next check.

### new:originals-help

`cue help storage` MUST say what `originals` covers. It leaves out program renders and private auditions. It also says that a project doesn't need the file at a take's `source_path` once the take is imported. `cue help check` says that `--audit` covers only what the saved program uses, and names `storage --verify` for the rest.

## Modified

## Removed

## Decisions

- verify-originals: The program audit doesn't change. It answers whether a delivery is sound, and a lost alternate take doesn't affect that.

## Notes

From issue #39. File size limits, files that Git ignores and a manifest of outside files are left out.

Saving a copy already goes through the same audio in `copyCatalogMedia` in `project/save_evidence.go`, and stops at the first problem. Share that list where possible, without `mix_artifacts` and `retained_auditions`. Add `spend_delivery_receipts`, whose files are named like MP3 takes, because a paid recording may not be attached to a take yet. `store.Measure` gives the digest. Close the catalog before reading the files, so that a large project doesn't block other commands.

A prototype on small synthetic projects found a missing take, scene edit and sound, and a take with changed bytes. It named both takes when two shared a file. Listening samples, generation references, scene mixes and paid orders were not tried. `storage --export` refuses to write inside `.cue`, so restoring from a recovery object takes an export and then a copy.

Change 0150 also adds fields to `storage`. The two don't depend on each other.
