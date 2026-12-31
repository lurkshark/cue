---
module: cue
---

## Motivation

An agent can run `cue storage` while a render is finishing in the same project. Each render stages its files in a temporary directory in `.cue` and removes it at the end. If that happens while `storage` is reading the directory, the command fails and suggests that the catalog may be damaged. The project is fine, and the same command works a moment later.

## Interface

## Added

### new:storage-dir-race
A directory in `.cue` that is removed while `storage` measures it MUST NOT make the command fail, even if `storage` has already opened it. The files that are gone aren't counted, and `usage` still adds up to `project_bytes`.

## Modified

## Removed

## Decisions

## Notes

Found in the review of pull request #66, which implements the changes up to 0153. This change needs `storage-totals` from that queue. CUE-360 already says this for a file.

`walkStorageUsage` in `project/storage_usage.go` accepts a directory that is gone before it is opened, but returns the error if `Readdir` finds that an open directory was removed. A prototype treated `fs.ErrNotExist` from `Readdir` as an empty directory.

To reproduce it, one process created and removed `program-stage-*` directories in `.cue`, each with one file, while `cue storage` ran in a loop for 22 seconds. It failed in 357 of 4,817 runs with `SOURCE_CATALOG_FAILED`. With the prototype it failed in none of 5,208. A real render wasn't timed against it. An eval can do the same in one process and needs enough runs to fail reliably without the fix.
