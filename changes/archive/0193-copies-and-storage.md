---
audit_rounds: 1
module: cue
phase: applied
run: 20270101T152132-b2561177d05241758562b349
---

## Motivation

Trying a different direction for a whole production means working in a copy. The old copies shared a recovery store and a cache with their parent, which took more code and more rules than the copies were worth. A production also holds paid recordings that can't be made again for free, so agents need to back them up, find damage, see what takes up space and free what can be computed again.

## Interface

`cue init PATH --from PROJECT` creates an independent copy of a committed project.

- `cue storage` reports sizes. `--verify` checks every stored file. `--clear` deletes what can be computed again.
- `cue storage --backup PATH` writes a complete second copy of the project. Unlike `cue init PATH --from PROJECT`, which starts a new project, a backup keeps the identity and the money.

## Added

### CUE-651
A copy MUST be a project of its own, with its own identity and every file it needs, that keeps working after the original is moved or deleted. Nothing done in one affects the other.

### CUE-652
A copy MUST keep the script, recordings with their receipts, edits, decisions, heard reports, issues with their audio, recipes and renders. If a file that these need is missing or damaged, the copy fails and names what uses it.

### CUE-653
A copy MUST NOT carry over the budget, grants, open orders, holds, charges or unapplied changes. If the original has unsettled parts, the result lists them as staying there. An existing path fails, and no partial copy is left.

### CUE-654
`cue storage` MUST report the project's total size and its parts, which add up to it, and the size of Cue's playback files next to it. A file with two names counts once, and one that disappears while it is measured doesn't make the command fail.

### CUE-655
Recordings, sounds, edits, renders, finished parts and the catalog MUST be separate parts. An unknown file counts as `other` and is never described as safe to delete.

### CUE-656
Without `--clear` or `--backup`, `cue storage` MUST NOT create, change or remove anything, follow a link, or read outside the project's data and Cue's own playback directory.

### CUE-657
`--verify` MUST check every stored recording, sound, reference, render and piece of evidence against its digest, including unselected takes and retired scenes. It works offline and in a moved project.

### CUE-658
Each problem MUST give the file's path, whether it is missing or damaged, and everything that uses it. One problem never hides another. The guidance says to put the original bytes back at that path.

### CUE-659
`--clear` MUST delete only finished parts that can be computed again and playback files that weren't returned in the last hour, and report how much it freed. A recording, a render, evidence or an open change is never deleted.

### CUE-660
A backup MUST be a complete project that opens with `--project` where it is, with its identity, budget, holds, charges, orders and recordings, checked against the digests while it is written. Its orders and grants can't send anything. Buying from a backup MUST need a new order and a new grant made there. An existing path fails. An interrupted backup leaves nothing that looks complete.

## Modified

## Removed

## Decisions

- Storage verification covers the full expected inventory even after it finds damage. It distinguishes missing files from files whose bytes don't match their recorded digest.
- Copy results list orders, unsettled provider parts, and unapplied changes under `left_with_original`, in `orders`, `parts`, and `changes` arrays of references.

## Notes

A backup and its original share one identity. Only one of them should go on ordering recordings, because neither sees what the other spends. Help says so.

Fail-first on the pre-implementation build. With CGO disabled and provider keys unset, `go test ./packages/cue/evals -run 'Test_CUE_(018|383|65[1-9]|660)_' -count=1 -v` built and exercised the public command boundary. Every added ID failed. The baseline rejected `init --from` with `USAGE` and had no `storage` command or help topic. The CUE-018 and CUE-383 help and unknown-command probes passed.

Audit correction fail-first used the same command with CGO disabled, provider keys unset, and Go module downloads disabled. All ten added IDs still failed at the missing public command boundary, including the new in-flight backup case after its four recordings were committed. All three help and unknown-command probes for CUE-018 and CUE-383 passed.

Linux evals use inotify to detect opens and reads of outside sentinel paths. The backup eval pauses the child after staging recording bytes and checks that staging is still incomplete before it changes retained recording tails. A separate unchecked-copy timing probe stopped while writing and published corrupted bytes in all 20 runs, with 65,536 to 24,555,608 of 39,936,176 recording bytes staged before mutation.


Implementation uses SQLite's online backup for a consistent catalog snapshot. Retained media is independently copied with its saved SHA-256 and checked again during publication by the store. The transfer directory contains no openable project root. The final destination is reserved exclusively, then the prepared metadata directory is installed in one rename.

A new project keeps the committed content revisions and recording receipts under a fresh project identity. It removes spending and unapplied changes and preserves the applied history. A backup keeps the same identity and ledger. Inherited orders and grants stay visible as historical data, but submit, grant, and provider collection cannot use them. Purchases in the backup require a local order and grant.

New retained program WAVs use owner-only mode 0600, like retained recording and evidence files. This allows the owner to restore or test damage to audio while keeping it private. Existing file permissions are unchanged, and integrity still depends on the full recorded digest.

Plain storage and verification use the read-only catalog probe, with temporary SQLite work kept in memory. They do not fall back to a writable catalog snapshot. Clear uses recorded playback return times and validates finished-part indexes before deletion. Each cache location has its own fallback namespace.

The offline public command suite passed with CGO disabled, provider keys unset and Go downloads disabled. Ran `go test ./packages/cue/evals -run 'Test_CUE_(001|002|003|018|383|553|65[1-9]|660)_' -count=1 -v`. This covered previous init, resolution, help, and cache recovery behavior, the filesystem link and disappearance probes, and both Linux interruption and in-flight recording mutation. A CLI smoke check also reopened a published delivery in the copy and backup after moving the original, compared exported WAVs, and checked the spending ledgers.

The previous full verification reported one CUE-395 failure at the 100 ms execution budget. Catalog acquisition still precedes the start of the script clock, and the 0193 in-memory temporary storage setting does not change the busy timeout. The fixture uses a rollback journal, so it does not take the WAL snapshot path. The test script `report(42)` triggers no saved changes or playback writes. With CGO disabled, provider keys unset, Go downloads disabled, and `taskset -c 0-1`, `go test ./packages/cue/evals -run '^Test_CUE_395_DefaultScriptTimeAndCatalogWaitAreIndependent$' -count=12` passed all 12 runs. `go test ./packages/cue/evals -run '^Test_CUE_(395|65[1-9]|660)_' -count=1` also passed, including the default 15-second deadline and all copy, storage, and backup evals.

## Provenance

- evals 2027-01-01T15:37:14.338376507Z agent=codex-gpt-6-2-sol-high delivery=host fireweed=0.3.2 playbook=8166530e0229b7590dd653f9fa89410297de4d1dc86a99a4be123a7c6c8208a6 tests=1111 failing=18 passing=1093
- audit 2027-01-01T15:38:14.453476105Z agent=codex-gpt-6-3-astra-high delivery=host fireweed=0.3.2 playbook=d07165ee60a1dfc33c7fb7539847425d0d782bf03907a858ad0efd72bb5ac5e3 tests=0 failing=0 passing=0
- evals 2027-01-01T15:51:23.161874979Z agent=codex-gpt-6-2-sol-high delivery=host fireweed=0.3.2 playbook=8166530e0229b7590dd653f9fa89410297de4d1dc86a99a4be123a7c6c8208a6 tests=1112 failing=19 passing=1093
- audit 2027-01-01T15:51:59.99905251Z agent=codex-gpt-6-3-astra-high delivery=host fireweed=0.3.2 playbook=d07165ee60a1dfc33c7fb7539847425d0d782bf03907a858ad0efd72bb5ac5e3 tests=0 failing=0 passing=0
- impl 2027-01-01T16:16:16.451160793Z agent=codex-gpt-6-2-sol-high delivery=host fireweed=0.3.2 playbook=207a5c2f00b27912675d61410b96197c1266336521f13d85cf071b47c901ffad tests=1113 failing=0 passing=1113

## Audit

No findings; checked CUE-651, CUE-652, CUE-653, CUE-654, CUE-655, CUE-656, CUE-657, CUE-658, CUE-659, CUE-660
