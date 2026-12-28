---
module: cue
set:
  depends_on:
    - audio
    - providers
    - store
---

## Motivation

The previous change added the `store` module for files that are written once and checked by digest. `cue` still has its own copy of that code. Two copies of the rules that protect paid recordings could drift apart.

Make `cue` call the module and delete its copy. The rules then have one home, with evals that test them directly.

## Interface

No visible change. Every command keeps its output and errors, and projects keep the same files on disk.

## Added

## Modified

## Removed

## Decisions

## Notes

Needs the change that adds the `store` module.

Keep the `Project` methods `stageMedia`, `linkMedia`, `openStoredMedia` and `verifyMedia` as one-line calls into the module. Most callers use those, so they don't change. `stageOriginal` stays because it probes audio while it writes, and so do the catalog tables, the project family walk and the `cue storage` inventory.

A scratch version passed all 1,613 `cue` eval cases. Two places need care:

- A saved copy of a project can find an object that another save already published after its own source file has gone. Check the shared object before reporting the missing source.
- `openProgramCache` creates its directory when asked, and treats a missing directory as an empty cache when it isn't.

`packages/cue/internal/project/storage.go` has local variables named `store` that hide the package name. Rename them.
