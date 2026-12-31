---
module: cue
phase: applied
run: 20261231T035415-394f4227a53fd8f4c4c7a8f9
---

## Motivation

An agent can run `cue storage` while a render is finishing in the same project. Each render stages its files in a temporary directory in `.cue` and removes it at the end. If that happens while `storage` is reading the directory, the command fails and suggests that the catalog may be damaged. The project is fine, and the same command works a moment later.

## Interface

## Added

### CUE-381
A directory in `.cue` that is removed while `storage` measures it MUST NOT make the command fail, even if `storage` has already opened it. The files that are gone aren't counted, and `usage` still adds up to `project_bytes`.

## Modified

## Removed

## Decisions

## Notes

Found in the review of pull request #66, which implements the changes up to 0153. This change needs `storage-totals` from that queue. CUE-360 already says this for a file.

`walkStorageUsage` in `project/storage_usage.go` accepts a directory that is gone before it is opened, but returns the error if `Readdir` finds that an open directory was removed. A prototype treated `fs.ErrNotExist` from `Readdir` as an empty directory.

To reproduce it, one process created and removed `program-stage-*` directories in `.cue`, each with one file, while `cue storage` ran in a loop for 22 seconds. It failed in 357 of 4,817 runs with `SOURCE_CATALOG_FAILED`. With the prototype it failed in none of 5,208. A real render wasn't timed against it. An eval can do the same in one process and needs enough runs to fail reliably without the fix.
## Provenance

- evals 2026-12-31T03:59:15.642582283Z agent=manual fireweed=0.3.2 playbook=8166530e0229b7590dd653f9fa89410297de4d1dc86a99a4be123a7c6c8208a6 tests=1892 failing=1 passing=1891
- audit 2026-12-31T03:59:22.304350366Z agent=manual fireweed=0.3.2 playbook=d07165ee60a1dfc33c7fb7539847425d0d782bf03907a858ad0efd72bb5ac5e3 tests=0 failing=0 passing=0
- impl 2026-12-31T04:04:03.743083775Z agent=manual fireweed=0.3.2 playbook=207a5c2f00b27912675d61410b96197c1266336521f13d85cf071b47c901ffad tests=1892 failing=0 passing=1892

## Audit

No findings; checked CUE-381
