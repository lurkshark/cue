---
module: cue
---

## Motivation

Trying a different direction for a whole production means working in a copy. The old copies shared a recovery store and a cache with their parent, which took more code and more rules than the copies were worth. A production also holds paid recordings that can't be made again for free, so agents need to back them up, find damage, see what takes up space and free what can be computed again.

## Interface

`cue init PATH --from PROJECT` creates an independent copy of a committed project.

- `cue storage` reports sizes. `--verify` checks every stored file. `--clear` deletes what can be computed again.
- `cue storage --backup PATH` writes a complete second copy of the project. Unlike `cue init PATH --from PROJECT`, which starts a new project, a backup keeps the identity and the money.

## Added

### new:was-cue-148
A copy MUST be a project of its own, with its own identity and every file it needs, that keeps working after the original is moved or deleted. Nothing done in one affects the other.

### new:was-cue-150
A copy MUST keep the script, recordings with their receipts, edits, decisions, heard reports, issues with their audio, recipes and renders. If a file that these need is missing or damaged, the copy fails and names what uses it.

### new:was-cue-149
A copy MUST NOT carry over the budget, grants, open orders, holds, charges or unapplied changes. If the original has unsettled parts, the result lists them as staying there. An existing path fails, and no partial copy is left.

### new:was-cue-360
`cue storage` MUST report the project's total size and its parts, which add up to it, and the size of Cue's playback files next to it. A file with two names counts once, and one that disappears while it is measured doesn't make the command fail.

### new:was-cue-361
Recordings, sounds, edits, renders, finished parts and the catalog MUST be separate parts. An unknown file counts as `other` and is never described as safe to delete.

### new:was-cue-363
Without `--clear` or `--backup`, `cue storage` MUST NOT create, change or remove anything, follow a link, or read outside the project's data and Cue's own playback directory.

### new:was-cue-369
`--verify` MUST check every stored recording, sound, reference, render and piece of evidence against its digest, including unselected takes and retired scenes. It works offline and in a moved project.

### new:was-cue-370
Each problem MUST give the file's path, whether it is missing or damaged, and everything that uses it. One problem never hides another. The guidance says to put the original bytes back at that path.

### new:was-cue-372
`--clear` MUST delete only finished parts that can be computed again and playback files that weren't returned in the last hour, and report how much it freed. A recording, a render, evidence or an open change is never deleted.

### new:backup
A backup MUST be a complete project that opens with `--project` where it is, with its identity, budget, holds, charges, orders and recordings, checked against the digests while it is written. Its orders and grants can't send anything. Buying from a backup MUST need a new order and a new grant made there. An existing path fails. An interrupted backup leaves nothing that looks complete.

## Modified

## Removed

## Decisions

- Storage verification covers the full expected inventory even after it finds damage. It distinguishes missing files from files whose bytes don't match their recorded digest.

## Notes

A backup and its original share one identity. Only one of them should go on ordering recordings, because neither sees what the other spends. Help says so.
