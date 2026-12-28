---
module: store
phase: applied
run: 20261228T011822-fff774a3b6658143368ff564
---

## Motivation

Cue promises that a retained recording never changes and that a damaged one is noticed. The code behind that promise is small, but it sits inside `packages/cue/internal/project`, which has 125 files. About 40 of them call it. It has no evals of its own, so its rules for links, partial writes and existing files are only tested through whole commands.

SYSTEM.md lets a module take over a separable responsibility and names storage as one. This change adds a module for files that are written once and checked by digest. The next change makes `cue` use it. The SQLite catalog stays in `cue`, because its tables follow the product's own concepts.

## Interface

Every operation takes an open directory and a file name inside it. A digest is a lowercase hex SHA-256. The package can:

- open a subdirectory or a stored file
- stage a new file, then publish it under its final name
- measure or verify a file's digest
- copy a verified file into another directory
- replace a private file, such as a cache entry, that is allowed to change

A caller can tell a digest mismatch, and a file that was swapped while it was being opened, from other errors. A missing file is reported as Go's `fs.ErrNotExist`. The package knows nothing about projects, audio formats or the catalog.

## Added

### STO-001
Opening a stored file MUST succeed only for a regular file, and opening a subdirectory only for a real directory. A symbolic link is refused in both cases, even when its target would be acceptable.

### STO-002
Staging MUST create a new read-only file from what the caller writes. If the name already exists, it returns an error and leaves that file unchanged. If the caller's write fails, no file remains under that name.

### STO-003
Publishing MUST give a staged file its final name without ever showing a partial file there, and report whether this call created the name. If the name already holds a file with the given digest, publishing succeeds and reports that it created nothing. If it holds anything else, publishing fails and leaves it unchanged.

### STO-004
Verifying MUST read the whole file and fail with a recognizable mismatch error when its bytes don't have the given digest. Measuring returns the digest and size, and stops with the caller's error if a check supplied by the caller fails.

### STO-005
Copying MUST publish a file with the source's bytes and return its size. The copy is a separate file on disk, never a hard link, so damage to one can't reach the other. If the source doesn't have the given digest, or the caller cancels, the copy fails and leaves no new file.

### STO-006
If the destination of a copy already has the given digest, copying MUST succeed and leave that file as it is. If it holds different bytes, copying MUST fail and leave it unchanged.

### STO-007
Replacing MUST switch a name from its complete old contents to the complete new contents, readable only by the owner. If the caller's write fails, the old file stays. It refuses a name held by a link, a directory, or a file with another hard link, because changing that file could change retained media.

## Modified

## Removed

## Decisions

## Notes

This moves code that works today. Copy it from `packages/cue/internal/project`: `media_store.go`, the digest and copy helpers in `storage.go` and `save_storage.go`, `openStorageDirectory` in `storage_family.go`, the `storage_clone_*.go` and `program_cache_links_*.go` files, and `replaceCacheFile` and `checkCacheFile` in `program_cache.go`. Leave the originals in place. The next change deletes them.

Three behaviors matter that an eval can't easily show:

- Staged files are synced before they're published, and the directory is synced after. If that last sync fails, the new name is removed again.
- A copy uses the filesystem's copy-on-write clone when it can, and verifies the clone too. Otherwise it verifies the bytes as it streams them.
- Opening compares the file it checked with the file it opened. `cue`'s cache retries on that error because another process may have just replaced the entry.

On Windows, syncing a directory isn't available and is skipped.

A scratch version was about 400 lines including `api.go`. With `cue` calling it, all 1,613 `cue` eval cases passed. A probe covered each spec above on Linux. Builds for macOS and Windows compiled, but their clone and link code wasn't run.

The Linux evals compiled and ran with CGO and module downloads disabled. The fail-first run rejected valid opens (STO-001), staging (STO-002), both competing publishers (STO-003), valid measurements (STO-004), a valid copy (STO-005), a copy onto matching bytes (STO-006), and a valid replacement (STO-007). The runtime failures came from the temporary store stub. The eval binary also cross-compiled for macOS arm64 and Windows amd64.

`fireweed verify immutable-files` passed in the evals phase with the B03 warning for the ratio of eval code to the temporary stub. All seven behaviors can be implemented by replacing `packages/store/internal/files/stub.go` and adding files in that disposable package. The public facade in `packages/store/api.go` delegates all operations there.

`fireweed verify immutable-files` passed in the implementation phase with all 30 Linux eval cases passing. Verification used a writable temporary Go cache with CGO and module downloads disabled. The concurrent publication eval passed 40 consecutive runs. A Linux probe also checked nested publication, refusal of a directory symlink with a trailing slash, propagation of a caller's EOF, cleanup on mid-copy cancellation, refusal of a hard link installed during a replacement callback, and rollback when the published directory could not be opened for sync.

The store eval binaries cross-compiled for macOS arm64 and Windows amd64. They were run on Linux only. On Windows, replacement files inherit the directory's ACL, as in Cue's cache implementation.

## Audit

No findings; checked STO-001, STO-002, STO-003, STO-004, STO-005, STO-006, STO-007
## Provenance

- evals 2026-12-28T01:23:41.712129913Z agent=sh fireweed=0.3.1 playbook=5e05bacdae954379b468564c11429c5532016e26a7afbcd418f9bdb9441e151c tests=30 failing=19 passing=11
- audit 2026-12-28T01:23:55.827223398Z agent=sh fireweed=0.3.1 playbook=af82dfbbb21a41a13c693f48de95ff7540e3b1a20f18c8f6a1a65e0106b7dc96 tests=0 failing=0 passing=0
- impl 2026-12-28T01:29:36.082959725Z agent=sh fireweed=0.3.1 playbook=5f856d6bcab308b9ff1a8a7c03b9d2547744112aba81dd30dea8f61ec8062b03 tests=30 failing=0 passing=30

