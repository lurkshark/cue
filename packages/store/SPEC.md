---
depends_on: []
id_prefix: STO
name: store
---

# store

Files that are written once and checked by digest. It knows no project, audio format or catalog.

## Specs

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

### STO-008
Publishing a staged directory MUST give it its final name in one step, with all its files. If anything already has that name, even an empty directory, publishing MUST fail with an error that matches `fs.ErrExist` and leave both unchanged. A staged name that is a link or a file is refused.

### STO-009
Checking a name MUST refuse exactly what replacing refuses: a link, a directory, or a file with another hard link. It changes nothing. A missing name returns an error that matches `fs.ErrNotExist`, so a caller can treat it separately.

## Decisions
