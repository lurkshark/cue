---
module: cue
---

## Motivation

A production lasts longer than one version of Cue. SYSTEM.md requires projects created on `main` to stay openable by later versions. Today the catalog has no version, so Cue infers its layout from which tables exist. An older Cue opens and edits a project written by a newer one, with no warning that it may lose or misread the newer records.

## Interface

SQLite's `user_version` in `.cue/catalog.sqlite` holds the schema version. Zero means a catalog from before this change. `CATALOG_TOO_NEW` is a new error code. No command arguments change.

## Added

### new:catalog-version
Cue MUST record its current schema version in every catalog it creates, including one created for a saved working copy.

### new:catalog-upgrade
The first command to open an older or unversioned catalog MUST upgrade it to the current version in one transaction, with every project record and the content revision unchanged. Simultaneous first commands MUST both succeed. An interrupted or failed upgrade leaves the catalog as it was, and the next command can retry.

### new:newer-catalog
When a catalog's version is newer than Cue supports, every command that uses the project MUST fail with `CATALOG_TOO_NEW`, state both versions and recommend updating Cue. It changes no project file and contacts no provider. Help still works.

## Modified

## Removed

## Decisions

## Notes

Existing projects create tables as features are first used, so an unversioned catalog can lack any of them. Cover at least a project with only a source, one with recordings and one with a spending ledger.

After an upgrade every table exists, so the checks for individual tables can be removed. That cleanup can be part of this implementation or a later maintenance change.
