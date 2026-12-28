---
module: store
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

### new:open-stored
Opening a stored file MUST succeed only for a regular file, and opening a subdirectory only for a real directory. A symbolic link is refused in both cases, even when its target would be acceptable.

### new:stage-file
Staging MUST create a new read-only file from what the caller writes. If the name already exists, it returns an error and leaves that file unchanged. If the caller's write fails, no file remains under that name.

### new:publish-file
Publishing MUST give a staged file its final name without ever showing a partial file there, and report whether this call created the name. If the name already holds a file with the given digest, publishing succeeds and reports that it created nothing. If it holds anything else, publishing fails and leaves it unchanged.

### new:verify-file
Verifying MUST read the whole file and fail with a recognizable mismatch error when its bytes don't have the given digest. Measuring returns the digest and size, and stops with the caller's error if a check supplied by the caller fails.

### new:copy-file
Copying MUST publish a file with the source's bytes and return its size. The copy is a separate file on disk, never a hard link, so damage to one can't reach the other. If the source doesn't have the given digest, or the caller cancels, the copy fails and leaves no new file.

### new:copy-existing
If the destination of a copy already has the given digest, copying MUST succeed and leave that file as it is. If it holds different bytes, copying MUST fail and leave it unchanged.

### new:replace-file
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
