---
module: store
---

## Motivation

`store` is meant to hold the rules that protect retained files, so that they have one home and their own evals. `cue` still keeps two of them, because the module doesn't offer what it needs.

- **Paid deliveries.** `cue` keeps a provider's reply as a directory that holds the audio and a receipt. It syncs and renames that directory itself.
- **Clearing the cache.** `cue` checks every cache file before it deletes any, using its own copy of the test that refuses links and hard links.

## Interface

Two new operations. One publishes a staged directory under its final name. The other checks whether an existing name could be replaced, and changes nothing.

## Added

### new:publish-directory
Publishing a staged directory MUST give it its final name in one step, with all its files. If anything already has that name, even an empty directory, publishing MUST fail with an error that matches `fs.ErrExist` and leave both unchanged. A staged name that is a link or a file is refused.

### new:check-replaceable
Checking a name MUST refuse exactly what replacing refuses: a link, a directory, or a file with another hard link. It changes nothing. A missing name returns an error that matches `fs.ErrNotExist`, so a caller can treat it separately.

## Modified

## Removed

## Decisions

## Notes

Sync the staged directory before the rename and its parent after it. The caller has already synced the files inside, because `Stage` does that. An eval can't easily show either sync.

A rename can silently replace an empty directory, so look for the name first. Two processes could still race between the check and the rename. `cue` can't, because the name includes a job that only one process submits, and a kept delivery is never empty.

The existing private `checkReplaceable` treats a missing name as replaceable. Keep that for `Replace`.

A scratch version added about 45 lines. The store evals passed, and a probe covered each case above on Linux.
