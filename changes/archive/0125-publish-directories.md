---
module: store
phase: applied
run: 20261228T085751-871445a06f1af3573e271b86
---

## Motivation

`store` is meant to hold the rules that protect retained files, so that they have one home and their own evals. `cue` still keeps two of them, because the module doesn't offer what it needs.

- **Paid deliveries.** `cue` keeps a provider's reply as a directory that holds the audio and a receipt. It syncs and renames that directory itself.
- **Clearing the cache.** `cue` checks every cache file before it deletes any, using its own copy of the test that refuses links and hard links.

## Interface

Two new operations. One publishes a staged directory under its final name. The other checks whether an existing name could be replaced, and changes nothing.

## Added

### STO-008
Publishing a staged directory MUST give it its final name in one step, with all its files. If anything already has that name, even an empty directory, publishing MUST fail with an error that matches `fs.ErrExist` and leave both unchanged. A staged name that is a link or a file is refused.

### STO-009
Checking a name MUST refuse exactly what replacing refuses: a link, a directory, or a file with another hard link. It changes nothing. A missing name returns an error that matches `fs.ErrNotExist`, so a caller can treat it separately.

## Modified

## Removed

## Decisions

## Notes

Sync the staged directory before the rename and its parent after it. The caller has already synced the files inside, because `Stage` does that. An eval can't easily show either sync.

A rename can silently replace an empty directory, so look for the name first. Two processes could still race between the check and the rename. `cue` can't, because the name includes a job that only one process submits, and a kept delivery is never empty.

The existing private `checkReplaceable` treats a missing name as replaceable. Keep that for `Replace`.

A scratch version added about 45 lines. The store evals passed, and a probe covered each case above on Linux.

The initial STO-008 and STO-009 evals compiled against stubs in internal/files/directory.go. They failed on publication, fs.ErrExist for occupied names, fs.ErrNotExist for a missing name and acceptance of a regular file. The implementation can reuse the directory and replacement helpers in internal/files.

Implementation passed full `fireweed verify` and an uncached `store` eval run with CGO disabled. Fireweed reported case-count warnings in the dependent `cue` module.

## Provenance

- evals 2026-12-28T08:58:34.923891901Z agent=manual fireweed=0.3.1 playbook=5e05bacdae954379b468564c11429c5532016e26a7afbcd418f9bdb9441e151c tests=39 failing=7 passing=32
- audit 2026-12-28T08:58:59.796131821Z agent=sh fireweed=0.3.1 playbook=af82dfbbb21a41a13c693f48de95ff7540e3b1a20f18c8f6a1a65e0106b7dc96 tests=0 failing=0 passing=0
- impl 2026-12-28T09:05:27.53518275Z agent=sh fireweed=0.3.1 playbook=5f856d6bcab308b9ff1a8a7c03b9d2547744112aba81dd30dea8f61ec8062b03 tests=1662 failing=0 passing=1662

## Audit

No findings; checked STO-008, STO-009
