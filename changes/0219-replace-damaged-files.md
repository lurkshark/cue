---
module: cue
fixes:
  - CUE-637
---

## Motivation

When a finished render is damaged on disk, Cue says to render it again. Rendering again fails because of the same damaged file, and the advice repeats. Putting a damaged recording back by adding the original file fails in the same way, although Cue has just been given the right bytes.

## Interface

Cue repairs a stored file when it has the exact bytes that belong there.

`cue render` puts a missing or damaged render back. `scene.add_take`, `project.add_sound`, a listening sample and a generation reference do the same for an original when they are given the same file again. The repair is complete when the command returns, also if `cue run` has no change to save. The result lists the repaired files in `restored`.

A file with other bytes never replaces anything. It is added as new audio, as before.

## Added

### new:replace-damaged-renders
Rendering again MUST replace a missing or damaged file of an earlier render when the new audio has the same digest. The earlier render then plays and exports again.

### new:restore-original-files
Adding a file whose bytes belong to a stored recording that is missing or damaged MUST put them back and keep the existing recording with its selection, edits and decisions. The result names what was restored.

## Modified

## Removed

## Decisions

- @spec(new:replace-damaged-renders,new:restore-original-files) Replace a stored file only after reading it and finding that its bytes don't match its digest, and only with bytes that do. The name never holds a partial file.

## Notes

Reproduced at `395386e`. Render the program, overwrite the master in `.cue` with other bytes, and run `cue render program` again. It fails with `STALE_AUDIO_SOURCE` every time. Rendering a scene with a damaged file fails with `INVALID_CATALOG`, which suggests a backup although nothing is wrong with the catalog.

`linkMedia` in `packages/cue/internal/project/media_store.go` uses `store.Publish`, which refuses a name that holds other bytes (STO-003). `store.Replace` switches the file in one step but refuses a file with a second hard link (STO-007). Don't weaken either rule. If a damaged file has a second link, report it with its path, as `cue storage --verify` does.

A take, an uncut render and a stem can share one digest, so check everything that uses the repaired file. Cover missing and damaged files, two processes that repair at the same time, and a damaged paid recording, which keeps its receipt and is usable again without a purchase.
