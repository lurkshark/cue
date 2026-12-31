---
audit_rounds: 1
module: cue
phase: applied
run: 20261231T005958-a42ebad79ae86b2994938c7e
---

## Motivation

In a 27-scene production, `storage --verify` reported zero bytes while the project's render cache alone held about 405 MiB. The zero was right for what the command counts, the audio enrolled for recovery by saved copies, but it read as the total for the project. A director who wants to know what takes up space, or what can be cleared, needs the real total and what it is made of.

## Interface

`storage`, with or without `--verify`, also returns:

- `project_bytes`, the size of the selected project's own data.
- `usage`, which divides it into `recordings`, `voice_samples`, `sounds`, `edits_and_renders`, `playback`, `render_cache`, `recovery`, `catalog` and `other`.
- `guidance`, which says what the totals cover.

Existing fields stay as they are.

## Added

### CUE-360
`project_bytes` MUST be the total size of the files in the selected project's `.cue` directory, and the parts in `usage` MUST add up to it. Every part is present, with zero if it is empty. A file that is stored under two names on disk is counted once. The total is a measurement at that moment, and a file that disappears while it is being measured doesn't make the command fail.

### CUE-361
Each file MUST be counted in one part. `playback` holds review pages and saved auditions, `recovery` holds the shared recovery objects, and `render_cache` holds what `cache --clear` can remove. A file that Cue doesn't recognize is counted under `other` and never described as safe to delete.

### CUE-362
`guidance` MUST say that `logical_bytes` and `distinct_objects` cover only audio enrolled by saved copies, and that zero there doesn't mean the project is empty. It says that saved copies, and files exported elsewhere, aren't part of `project_bytes`. If `render_cache` isn't empty, it names `cache --clear` as the way to free that space. `cue help storage` explains the same difference.

### CUE-363
`storage` MUST NOT change, create or remove a file, follow a symbolic link, or read outside the selected project's own data to compute these totals.

## Modified

## Removed

## Decisions

- storage-totals: There is no new cleanup command. The render cache is the only part that Cue can always rebuild, and it already has one.

## Notes

From issue #38. A cleanup preview and a scan of exported files are left out.

`Storage` in `project/storage.go` reads the `storage_members` table, which stays empty until a project is saved. In a small test project with 67 MB in `.cue`, the report was zero and the render cache held 39 MB. `cache` lists the cache files. `linkMedia` publishes files as hard links in `packages/store`, so a file can briefly have two names. File names start with their kind, such as `recording-`, `edit-`, `sound-` and `review-v2-`.

The public evals in `packages/cue/evals/storage_totals_test.go` build media through Cue commands, measure the resulting files, and compare the use of disk space before and after `cache --clear`. They exercise both report modes from the parent and a connected saved copy, and check the retained recovery report and verification. The filesystem cases cover hard links, separate files with identical bytes, disappearing files, symbolic links, an explicit project competing with the caller's project, and catalogs with older and newer versions.

The Linux CUE-363 eval watches for opens and reads of a competing project and a local export during each report mode. It also checks for traversal through a second symbolic link outside `.cue` when a control lookup shows that the fixture's filesystem records link access times. The access eval passes on the baseline, and the older-catalog rewrite still supplies fail-first evidence for CUE-363.

Fail-first command: `env -u OPENROUTER_API_KEY -u FAL_KEY CGO_ENABLED=0 go test -mod=readonly ./packages/cue/evals -run '^Test_CUE_36[0-3]_' -count=1`. The baseline ran successfully through fixture setup and failed on missing project totals and usage for CUE-360 and CUE-361, absent report guidance and incomplete help for CUE-362, and a rewrite of the live older catalog in both report modes for CUE-363.

Implementation-writable paths are `packages/cue/internal/project/storage.go` and new files in the same directory for measurement and classification, `packages/cue/internal/project/program_cache.go` for the existing cache file rules, and `packages/cue/internal/entry/help.go` for storage help. `packages/cue/internal/entry/run.go` prepares the live catalog before dispatch, and `packages/cue/internal/project/catalog.go`, `source.go`, and `catalog_version.go` contain the available catalog read and compatibility paths. Storage totals need to preserve the newer-catalog rejection and the existing family recovery inventory.
## Provenance

- evals 2026-12-31T01:07:24.003281875Z agent=manual fireweed=0.3.2 playbook=8166530e0229b7590dd653f9fa89410297de4d1dc86a99a4be123a7c6c8208a6 tests=1837 failing=22 passing=1815
- audit 2026-12-31T01:07:56.392788573Z agent=manual fireweed=0.3.2 playbook=d07165ee60a1dfc33c7fb7539847425d0d782bf03907a858ad0efd72bb5ac5e3 tests=0 failing=0 passing=0
- evals 2026-12-31T01:13:00.89520257Z agent=manual fireweed=0.3.2 playbook=8166530e0229b7590dd653f9fa89410297de4d1dc86a99a4be123a7c6c8208a6 tests=1840 failing=22 passing=1818
- audit 2026-12-31T01:13:28.409829537Z agent=manual fireweed=0.3.2 playbook=d07165ee60a1dfc33c7fb7539847425d0d782bf03907a858ad0efd72bb5ac5e3 tests=0 failing=0 passing=0
- impl 2026-12-31T01:22:18.160667043Z agent=manual fireweed=0.3.2 playbook=207a5c2f00b27912675d61410b96197c1266336521f13d85cf071b47c901ffad tests=1840 failing=0 passing=1840

## Audit

No findings; checked CUE-360, CUE-361, CUE-362, CUE-363
