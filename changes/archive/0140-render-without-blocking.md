---
module: cue
phase: applied
run: 20261230T221634-8f5fb61bd71a040acf98ece1
---

## Motivation

In a 27-scene production, planning failed with `CATALOG_BUSY`, and two recordings that OpenRouter had delivered failed with `OPENROUTER_RECORDING_STORE_FAILED`. Cue already waits 20 seconds for the catalog, but checking a program can hold it for longer. In a test project with 22 MP3 scenes, `check program` made another command fail with `CATALOG_BUSY` after 20 seconds, and `status` took just as long to answer. An agent should be able to order, review and edit while a long program is being checked or rendered.

## Interface

No new commands or fields. This covers `program`, `check program`, `render program` and `check program --audit`, with or without `--cold`.

## Added

### CUE-311
While one of these commands decodes, mixes, masters or measures audio, other commands MUST be able to read and change the project without waiting for that audio work. They return the same results as when nothing else is running.

### CUE-312
A recording that a provider delivers during that work MUST be saved with the job as usual. The submission succeeds with one request and one hold, and needs no `recover`.

### CUE-313
Each of these commands MUST use the project as it was when the command started reading. Its `revision`, inputs, audio and findings all describe that revision, even if another command commits a change before it finishes. A render that finishes after such a change is saved, and is reported as stale by the same rules as any older render.

### CUE-314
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

The Linux evals use a subprocess running the public facade. They pause it at a system call that reads a retained audio fixture, then run other commands while processing is paused. The deadline guards the blocked-command case. Fixture length and decoder speed determine neither when the gate is reached nor when the eval releases it.

Fail-first command was `env -u OPENROUTER_API_KEY -u FAL_KEY CGO_ENABLED=0 GOPROXY=off go test ./packages/cue/evals -run '^Test_CUE_(311|312|313|314)_' -v -count=1`.

- CUE-311. The take selection commit stalled while each of the six public program forms was paused. The idle status control returned and the selection completed after release.
- CUE-312. The offline OpenRouter delivery could not finish saving while the cold audit was paused. After release, the same job and hold retained the exact response bytes with one POST and no recovery.
- CUE-313. The replacement take could not be selected before the paused command continued in any of the six forms. The evals compare the starting identity, manifests, exact artifact digest, and audit findings against controls. An affected render must reopen as stale after the replacement.
- CUE-314. The overlapping budget write stalled in both the successful check and the `MASTER_PEAK_LIMIT` render-error case. The baseline already keeps its existing scratch private and removes it after release. Those checks passed and the evals retain them for the concurrent implementation.

Implementation can edit `packages/cue/internal/project/program_artifact.go` for the shared program read path, saved render, and spool lifecycle, and `packages/cue/internal/project/delivery_audit.go` for the audit read path. Snapshot ownership and cleanup can live in a disposable file under `packages/cue/internal/project/`. The existing provider save path is in `packages/cue/internal/project/provider_delivery.go`. The evals use the current command interface and need no stub.
## Audit

No findings; checked CUE-311, CUE-312, CUE-313, CUE-314
## Provenance

- evals 2026-12-30T22:28:17.335394103Z agent=manual fireweed=0.3.2 playbook=8166530e0229b7590dd653f9fa89410297de4d1dc86a99a4be123a7c6c8208a6 tests=1696 failing=18 passing=1678
- audit 2026-12-30T22:28:45.227538342Z agent=manual fireweed=0.3.2 playbook=d07165ee60a1dfc33c7fb7539847425d0d782bf03907a858ad0efd72bb5ac5e3 tests=0 failing=0 passing=0
- impl 2026-12-30T22:36:11.022175439Z agent=manual fireweed=0.3.2 playbook=207a5c2f00b27912675d61410b96197c1266336521f13d85cf071b47c901ffad tests=1696 failing=0 passing=1696

