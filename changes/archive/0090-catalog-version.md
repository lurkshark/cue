---
audit_rounds: 1
module: cue
phase: applied
run: 20261227T014424-8fed89ec205e4fb83ec43c39
---

## Motivation

A production lasts longer than one version of Cue. SYSTEM.md requires projects created on `main` to stay openable by later versions. Today the catalog has no version, so Cue infers its layout from which tables exist. An older Cue opens and edits a project written by a newer one, with no warning that it may lose or misread the newer records.

## Interface

SQLite's `user_version` in `.cue/catalog.sqlite` holds the schema version. Zero means a catalog from before this change. `CATALOG_TOO_NEW` is a new error code. No command arguments change.

## Added

### CUE-222
Cue MUST record its current schema version in every catalog it creates, including one created for a saved working copy.

### CUE-223
The first command to open an older or unversioned catalog MUST upgrade it to the current version in one transaction, with every project record and the content revision unchanged. Simultaneous first commands MUST both succeed. An interrupted or failed upgrade leaves the catalog as it was, and the next command can retry.

### CUE-224
When a catalog's version is newer than Cue supports, every command that uses the project MUST fail with `CATALOG_TOO_NEW`, state both versions and recommend updating Cue. It changes no project file and contacts no provider. Help still works.

## Modified

## Removed

## Decisions

The first versioned catalog uses schema version 1.

## Notes

Existing projects create tables as features are first used, so an unversioned catalog can lack any of them. Cover at least a project with only a source, one with recordings and one with a spending ledger.

After an upgrade every table exists, so the checks for individual tables can be removed. That cleanup can be part of this implementation or a later maintenance change.

Fail-first verification used `CGO_ENABLED=0 go test ./packages/cue/evals -run '^Test_CUE_(222|223|224)_' -count=1 -v` with an isolated Go build cache and provider credentials unset. All three IDs failed on the current implementation.

- CUE-222. A source import and a saved working copy each created a catalog with `user_version` zero. The saved copy was inspected before any command reopened it.
- CUE-223. The first read left the source, recording, and spending fixtures at version zero with the tested tables still absent. Two concurrent reads succeeded without performing an upgrade. A read during the held SQLite transaction also succeeded instead of reporting a blocked upgrade.
- CUE-224. Project reads and writes proceeded at the newer version. Submission and billing each reached the offline transport, and help continued to work.

The existing evals for CUE-004, CUE-029, CUE-148, CUE-188, CUE-191, and CUE-215 passed. `go vet ./packages/cue/evals` passed with CGO disabled.

The implementation phase can use `packages/cue/internal/project/source.go` and `save_catalog.go` for CUE-222, `packages/cue/internal/project/catalog.go` and `source.go` for CUE-223, and `packages/cue/internal/project/project.go` and `packages/cue/internal/entry/run.go` for CUE-224. All are in the implementation-writable zone.

The audit follow-up adds a CUE-223 eval that holds the legacy read snapshot in SQLite WAL mode while a fresh process opens the project. It requires one durable write transaction and verifies both the restored tables and the new `user_version`. A temporary SQLite calibration observed one commit when the schema and version changed together and two commits when they changed separately in either order. The three assigned IDs still fail on the current implementation with CGO disabled and provider credentials unset. The new eval observed zero commits, version zero, and all three tables still absent.

With the three fail-first IDs skipped, `go test ./... -skip '^Test_CUE_(222|223|224)_' -count=1` passed. `go vet ./packages/cue/evals` also passed.

Implementation verification passed the CUE-222 through CUE-224 evals with CGO disabled and provider credentials unset. Smoke checks preserved source bytes and the content revision in a catalog containing only the historical source table. A project created by the prior binary reported the same status, budget, and handoff after the upgrade.

Version 42 was refused without changing project files in checkpointed WAL, active WAL, WAL without a shared-memory file, and interrupted rollback-journal cases. The active WAL check also passed when Cue and the WAL writer shared a process. Concurrent first opens in WAL mode and reopening a legacy catalog after an interrupted rollback-journal write also succeeded.

`fireweed verify catalog-version` passed all 1,444 cases. `go vet ./...` and the Windows amd64 cross-build passed with CGO disabled.

## Audit

No findings; checked CUE-222, CUE-223, CUE-224
## Provenance

- evals 2026-12-27T01:51:37.481922Z agent=sh fireweed=0.3.1 playbook=5e05bacdae954379b468564c11429c5532016e26a7afbcd418f9bdb9441e151c tests=1443 failing=21 passing=1422
- audit 2026-12-27T01:52:22.636463Z agent=sh fireweed=0.3.1 playbook=af82dfbbb21a41a13c693f48de95ff7540e3b1a20f18c8f6a1a65e0106b7dc96 tests=0 failing=0 passing=0
- evals 2026-12-27T01:57:56.160151Z agent=sh fireweed=0.3.1 playbook=5e05bacdae954379b468564c11429c5532016e26a7afbcd418f9bdb9441e151c tests=1444 failing=22 passing=1422
- audit 2026-12-27T01:58:22.851993Z agent=sh fireweed=0.3.1 playbook=af82dfbbb21a41a13c693f48de95ff7540e3b1a20f18c8f6a1a65e0106b7dc96 tests=0 failing=0 passing=0
- impl 2026-12-27T02:14:19.895811Z agent=sh fireweed=0.3.1 playbook=5f856d6bcab308b9ff1a8a7c03b9d2547744112aba81dd30dea8f61ec8062b03 tests=1444 failing=0 passing=1444

