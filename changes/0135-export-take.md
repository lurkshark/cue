---
module: cue
---

## Motivation

A director rebuilding a production from a clean checkout needed the original recordings. Cue had kept them, but `cue export` doesn't accept a take. The director's script read the files inside `.cue` by their internal names, which Cue doesn't promise to keep.

## Interface

`export take:ID PATH`

## Added

### new:export-take-original
`export take:ID PATH` MUST write the exact original bytes of that take to a new file, in the format it was recorded in. Any retained take works, including one that isn't selected or whose scene is retired. The result gives the `ref`, `path`, `format` and `digest`. The digest is the one that `show take:ID` reports.

### new:export-take-offline
Exporting a take MUST NOT contact a provider or change the project. It works in a moved project that no longer has the file the take was imported from.

### new:export-take-damaged
When the retained recording is missing or altered, the export MUST fail with `STALE_AUDIO_SOURCE` and name the take. An unknown take fails with `TAKE_NOT_FOUND`. An existing destination fails with `EXPORT_EXISTS` and stays as it was. None of these leaves a new file behind.

## Modified

## Removed

## Decisions

- export-take: Cue does not convert the recording or change the file extension. `format` says whether the file is `wav` or `mp3`.

## Notes

Part of issue #39. Its portability check for files outside Cue is left out, because Cue can't know which outside files a finishing script needs.

`export` is handled in `entry/run.go`. `ExportSound` in `project/sound.go` is the closest pattern, and `verifyOriginal` in `project/recording.go` checks the digest. Export help should name the new form and say that the file keeps its original format. A prototype passed the existing evals.
