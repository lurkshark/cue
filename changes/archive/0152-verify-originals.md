---
module: cue
phase: applied
run: 20261231T013533-028abfc8bf5328c1884bb7c6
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

### CUE-369

`storage --verify` MUST check the retained audio of the selected project against its recorded digest. This covers every take, sound, listening sample, generation reference, saved scene edit and saved scene mix, and every recording received for a paid order. It includes audio that the program doesn't use, such as unselected takes and retired scenes. It works offline, in a moved project and in one that has never been saved as a copy.

### CUE-370

Each entry in `problems` MUST name every reference that uses the file. `path` is relative to the project root. `integrity` is `missing` when the file is absent and `corrupt` when its bytes differ from the digest or can't be read. A file that several references share is checked and listed once. The list is empty when everything matches.

### CUE-371

One damaged file MUST NOT stop the check or hide another. As with damaged recovery objects, the command still succeeds and reports what it found. It doesn't change, create or remove a file.

### CUE-372

`guidance` MUST say to put the exact original bytes back at `path`, from a backup or another copy of the project. When a verified recovery object has the same digest, it also names `storage --export`, which writes that object to a new file to copy from. After the file is restored, the entry is gone from the next check.

### CUE-373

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

The public evals in `packages/cue/evals/verify_originals_test.go` cover moved projects without saved copies, unselected and retired recordings, retained voice media, historical edits and mixes, paid deliveries before and after take installation, shared files, read-only verification, exact recovery export, and program audit scope.

On the pre-implementation baseline, `go test ./packages/cue/evals -run 'Test_CUE_(369|370|371|372|373)_' -count=1 -v` ran all seven test cases with `CGO_ENABLED=0`, `GOPROXY=off`, `GOSUMDB=off`, `GOTOOLCHAIN=local`, and provider keys unset. The fixtures reached their expected assertions. CUE-369 through CUE-372 failed because `storage --verify` omitted `originals`. CUE-373 failed on coverage and scope in both help topics and on the absent report in the render and audition exclusion check. The cold program audit succeeded and returned equivalent results after the unused take was removed.

Implementation can add the verification report, integrity checks, and recovery guidance in `packages/cue/internal/project/storage.go` or a companion file. The inventory code can reuse the catalog queries and media naming in `packages/cue/internal/project/save_evidence.go` and `packages/cue/internal/project/provider_delivery.go`. Both help topics live in `packages/cue/internal/entry/help.go`. These paths are implementation-writable.
## Audit

No findings; checked CUE-369, CUE-370, CUE-371, CUE-372, CUE-373
## Provenance

- evals 2026-12-31T01:44:00.075172382Z agent=manual fireweed=0.3.2 playbook=8166530e0229b7590dd653f9fa89410297de4d1dc86a99a4be123a7c6c8208a6 tests=1867 failing=9 passing=1858
- audit 2026-12-31T01:44:27.168618726Z agent=manual fireweed=0.3.2 playbook=d07165ee60a1dfc33c7fb7539847425d0d782bf03907a858ad0efd72bb5ac5e3 tests=0 failing=0 passing=0
- impl 2026-12-31T01:51:35.570225841Z agent=manual fireweed=0.3.2 playbook=207a5c2f00b27912675d61410b96197c1266336521f13d85cf071b47c901ffad tests=1867 failing=0 passing=1867

