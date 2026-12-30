---
module: cue
---

## Motivation

In a 27-scene production, planning failed with `CATALOG_BUSY`, and two recordings that OpenRouter had delivered failed with `OPENROUTER_RECORDING_STORE_FAILED`. Cue already waits 20 seconds for the catalog, but checking a program can hold it for longer. In a test project with 22 MP3 scenes, `check program` made another command fail with `CATALOG_BUSY` after 20 seconds, and `status` took just as long to answer. An agent should be able to order, review and edit while a long program is being checked or rendered.

## Interface

No new commands or fields. This covers `program`, `check program`, `render program` and `check program --audit`, with or without `--cold`.

## Added

### new:work-during-program-audio
While one of these commands decodes, mixes, masters or measures audio, other commands MUST be able to read and change the project without waiting for that audio work. They return the same results as when nothing else is running.

### new:recording-during-program-audio
A recording that a provider delivers during that work MUST be saved with the job as usual. The submission succeeds with one request and one hold, and needs no `recover`.

### new:program-reads-one-revision
Each of these commands MUST use the project as it was when the command started reading. Its `revision`, inputs, audio and findings all describe that revision, even if another command commits a change before it finishes. A render that finishes after such a change is saved, and is reported as stale by the same rules as any older render.

### new:program-leaves-no-copy
When one of these commands succeeds or returns an error, it MUST leave no temporary copy of project data behind. Any copy it makes while running is readable only by the user.

## Modified

## Removed

## Decisions

- render-without-blocking: Longer waits are not the fix. The time needed grows with the length of the program, and any fixed limit can be passed.
- render-without-blocking: Saving a finished render still needs the catalog for a moment, like any other write.

## Notes

From issue #49. Its batch planning and dispatch are left out and stay with #28. The issue doesn't say what held the catalog in that production. This is the one cause that could be reproduced, and it gives both reported errors.

The catalog uses SQLite's rollback journal, where an open read transaction stops every commit. A writer that is waiting to commit then stops new readers too. `prepareProgram` in `project/program_artifact.go` keeps its read transaction open while it decodes and resamples every scene. `AuditDelivery` in `project/delivery_audit.go` does the same for a whole cold render. Mastering in `CheckProgram` and `RenderProgram` already runs after the transaction closes.

A prototype copied the catalog with `VACUUM INTO` to a private temporary directory, closed the original and read from the copy. Media still came from the project. In the 22-scene project a write went from failing after 20.2 seconds to finishing in 0.6, and `status` from 19.7 seconds to 0.1. The existing evals passed. Switching the catalog to WAL is another way, but it adds files next to the catalog and changes what a copied project must include.

For the evals, a cold audit is the clearest case. Before this change, another command's write can't finish until the audit exits. In `check program` only the first part of the work holds the catalog, so a write that finishes before the check exits proves nothing.
