---
module: cue
phase: applied
run: 20261230T004515-e35d16d18eac39115d3e7cfa
---

## Motivation

A director rebuilding a production from a clean checkout needed the original recordings. Cue had kept them, but `cue export` doesn't accept a take. The director's script read the files inside `.cue` by their internal names, which Cue doesn't promise to keep.

## Interface

`export take:ID PATH`

## Added

### CUE-297
`export take:ID PATH` MUST write the exact original bytes of that take to a new file, in the format it was recorded in. Any retained take works, including one that isn't selected or whose scene is retired. The result gives the `ref`, `path`, `format` and `digest`. The digest is the one that `show take:ID` reports.

### CUE-298
Exporting a take MUST NOT contact a provider or change the project. It works in a moved project that no longer has the file the take was imported from.

### CUE-299
When the retained recording is missing or altered, the export MUST fail with `STALE_AUDIO_SOURCE` and name the take. An unknown take fails with `TAKE_NOT_FOUND`. An existing destination fails with `EXPORT_EXISTS` and stays as it was. None of these leaves a new file behind.

## Modified

## Removed

## Decisions

- export-take: Cue does not convert the recording or change the file extension. `format` says whether the file is `wav` or `mp3`.

## Notes

Part of issue #39. Its portability check for files outside Cue is left out, because Cue can't know which outside files a finishing script needs.

`export` is handled in `entry/run.go`. `ExportSound` in `project/sound.go` is the closest pattern, and `verifyOriginal` in `project/recording.go` checks the digest. Export help should name the new form and say that the file keeps its original format. A prototype passed the existing evals.
## Provenance

- evals 2026-12-30T00:50:11.156989085Z agent=manual fireweed=0.3.1 playbook=5e05bacdae954379b468564c11429c5532016e26a7afbcd418f9bdb9441e151c tests=1660 failing=3 passing=1657
- audit 2026-12-30T00:50:39.702316012Z agent=manual fireweed=0.3.1 playbook=af82dfbbb21a41a13c693f48de95ff7540e3b1a20f18c8f6a1a65e0106b7dc96 tests=0 failing=0 passing=0
- impl 2026-12-30T00:55:01.539810558Z agent=manual fireweed=0.3.1 playbook=5f856d6bcab308b9ff1a8a7c03b9d2547744112aba81dd30dea8f61ec8062b03 tests=1660 failing=0 passing=1660

## Audit

No findings; checked CUE-297, CUE-298, CUE-299
