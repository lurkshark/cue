---
fixes:
    - CUE-637
module: cue
phase: applied
run: 20270102T035145-4418d84923ebd34d11846607
---

## Motivation

When a finished render is damaged on disk, Cue says to render it again. Rendering again fails because of the same damaged file, and the advice repeats. Putting a damaged recording back by adding the original file fails in the same way, although Cue has just been given the right bytes.

## Interface

Cue repairs a stored file when it has the exact bytes that belong there.

`cue render` puts a missing or damaged render back. `scene.add_take`, `project.add_sound`, a listening sample and a generation reference do the same for an original when they are given the same file again. The repair is complete when the command returns, also if `cue run` has no change to save. The result lists the repaired files in `restored`.

A file with other bytes never replaces anything. It is added as new audio, as before.

## Added

### CUE-674
Rendering again MUST replace a missing or damaged file of an earlier render when the new audio has the same digest. The earlier render then plays and exports again.

### CUE-675
Adding a file whose bytes belong to a stored recording that is missing or damaged MUST put them back and keep the existing recording with its selection, edits and decisions. The result names what was restored.

## Modified

## Removed

## Decisions

- @spec(CUE-674,CUE-675) Replace a stored file only after reading it and finding that its bytes don't match its digest, and only with bytes that do. The name never holds a partial file.

## Notes

Reproduced at `395386e`. Render the program, overwrite the master in `.cue` with other bytes, and run `cue render program` again. It fails with `STALE_AUDIO_SOURCE` every time. Rendering a scene with a damaged file fails with `INVALID_CATALOG`, which suggests a backup although nothing is wrong with the catalog.

`linkMedia` in `packages/cue/internal/project/media_store.go` uses `store.Publish`, which refuses a name that holds other bytes (STO-003). `store.Replace` switches the file in one step but refuses a file with a second hard link (STO-007). Don't weaken either rule. If a damaged file has a second link, report it with its path, as `cue storage --verify` does.

A take, an uncut render and a stem can share one digest, so check everything that uses the repaired file. Cover missing and damaged files, two processes that repair at the same time, and a damaged paid recording, which keeps its receipt and is usable again without a purchase.

Fail-first on `31a93b9` with `CGO_ENABLED=0` and provider keys unset. CUE-637's suggested rerender fails with `STALE_AUDIO_SOURCE`. For CUE-674, a missing scene render is recreated without being listed in `restored`, a damaged scene render fails with `INVALID_CATALOG`, and concurrent program rerenders fail against a damaged master. For CUE-675, exact-file retries fail with `STALE_AUDIO_SOURCE` for takes and `SOUND_EXISTS` for sounds. Re-adding a listening sample or generation reference stages changes without repairing the original.

Implementation can use the existing publication paths in `internal/project/scene_render.go`, `internal/project/program_artifact.go` and `internal/project/media_store.go`, and the script paths in `internal/project/script_recordings.go` and `internal/project/script_voice.go`. The internal command and script-host results can expose `restored` through the existing public command boundary.

Repairs report project-relative paths and serialize publication with the catalog writer. Script repairs use the exact staged bytes and publish after script and result validation, including runs with no editable changes. A repair of the active generation reference preserves its permission. An explicitly new recording identity still stages its new entry when its bytes repair a shared file.

`fireweed verify --quick` passed with CGO disabled and provider keys unset. The focused CUE-637, CUE-674 and CUE-675 evals exercised historical playback and export, concurrent repair, hard-link refusal, and reuse of a repaired paid take.

## Provenance

- evals 2027-01-02T04:01:27.85514697Z agent=codex-gpt-6-2-sol-high delivery=host fireweed=0.3.2 playbook=8166530e0229b7590dd653f9fa89410297de4d1dc86a99a4be123a7c6c8208a6 tests=1332 failing=12 passing=1320
- audit 2027-01-02T04:02:23.849841704Z agent=codex-gpt-6-3-astra-high delivery=host fireweed=0.3.2 playbook=d07165ee60a1dfc33c7fb7539847425d0d782bf03907a858ad0efd72bb5ac5e3 tests=0 failing=0 passing=0
- impl 2027-01-02T04:12:47.978409283Z agent=codex-gpt-6-2-sol-high delivery=host fireweed=0.3.2 playbook=207a5c2f00b27912675d61410b96197c1266336521f13d85cf071b47c901ffad tests=1332 failing=0 passing=1332

## Audit

No findings; checked CUE-674, CUE-675, CUE-637
