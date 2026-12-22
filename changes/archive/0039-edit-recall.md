---
module: cue
phase: applied
run: 20261222T171237-e0addadeb1d8f74ad34c94e8
---

## Motivation

Conflicting feedback may call for an earlier edit or an uncut comparison several sessions later.

## Interface

cue takes SCENE --keep NAME edited --reason TEXT; cue show edit:ID; cue listen edit:ID; scene.edit_at(ID).

Use the retained cue.Run or cue.RunWith boundary. See cue-design.md §§ 4, 6, 8, 11.

## Added

### CUE-101
Keep and replay MUST bind the exact active cuts and rendered digest independently of later edits. A named comparison MUST allow original, replacement and repaired windows in one labeled reel. Reject corrupt or unrepeatable saved edits.

### CUE-102
Cue MUST list prior edit IDs, reasons, parents and current flag. Resolve an old direct edit as well as a proposal without recreating it in new code. Allow staging a prior version as a new edit with normal validation. Preserve newer history and never relabel the old commit as current.

## Modified

## Removed

## Decisions

- An edited name shares the existing scene-local name namespace and uses the existing whole-name and timed comparison selectors. Saved edit playback with damaged render bytes or a changed source returns `STALE_AUDIO_SOURCE`.
- `cue show edit:ID` exposes `ref`, `scene`, `digest`, `frames`, and `time_map.spans` on the 48 kHz edit clock. `cue takes SCENE` exposes chronological `edits` entries with `ref`, `reason`, `parent`, and `current`, where the parent is the edit active immediately before the commit.
- `scene.edit_at(ID).audio` exposes the full saved audio for a bare committed edit ID or saved proposal ID belonging to the scene. Pass the audio to `scene.set_edit` to stage it against the live edit.
- Edit history entries expose any saved comparison names and their reasons under `names`.

## Notes

- `CGO_ENABLED=0 GOPROXY=off go test ./packages/cue/evals -run '^Test_CUE_10[12]_' -count=1 -v` built and exercised both IDs through the public facade. CUE-101 reached `takes --keep` and returned `PERFORMANCE_NOT_FOUND` for `edited`. CUE-102 reopened three successful edit commits, then failed because the catalog omitted the edit history and the script host lacked `Scene.edit_at`.
- The evals use separate invocations, a fresh audition cache, and synthetic stereo recordings. They check saved edit provenance and replay, independent comparison windows, damaged render and source bytes, historical direct and proposal lookup, repair validation, and a new commit that preserves playback of the superseded cut.
- `CGO_ENABLED=0 GOPROXY=off fireweed verify edit-recall` passed the evals phase with 658 passing cases, 2 skipped cases, and 4 expected fail-first cases including the history subtest. Existing B02 case-count warnings remain for CUE-005, CUE-013, CUE-018, and CUE-060.
- The writable command paths are in `packages/cue/internal/entry/takes.go`, `run.go`, `listen.go`, `batch.go`, and `help.go`. Catalog and history can extend `packages/cue/internal/project/performances.go`, `performance_edit.go`, `run_commit.go`, `review.go`, and `proposals.go`. Hosted lookup and discovery can extend `packages/cue/internal/hosted/performance_edit.go` and `registry.go`. The existing public facade provides fail-first evidence without a new stub.
- `CGO_ENABLED=0 GOPROXY=off go test ./packages/cue/evals -run '^Test_CUE_10[12]_' -count=1 -v` passed, including exact stereo replay after later edits, damaged-media rejection, historical proposal lookup, and repair validation on recommit.
- `CGO_ENABLED=0 GOPROXY=off fireweed verify edit-recall` passed the impl phase. The existing B02 case-count warnings for CUE-005, CUE-013, CUE-018, and CUE-060 remain.
- A temporary Go test overlay exercised same-name retries, collisions between raw and edited names, and bit-exact recall of expired proposals that auditioned an unchanged raw performance or committed edit. It passed through the public facade with offline synthetic audio.
## Audit

No findings; checked CUE-101, CUE-102
## Provenance

- evals 2026-12-22T17:19:54.145765Z agent=manual fireweed=0.3.1 playbook=5e05bacdae954379b468564c11429c5532016e26a7afbcd418f9bdb9441e151c tests=664 failing=4 passing=658
- audit 2026-12-22T17:20:18.446477Z agent=codex fireweed=0.3.1 playbook=af82dfbbb21a41a13c693f48de95ff7540e3b1a20f18c8f6a1a65e0106b7dc96 tests=0 failing=0 passing=0
- impl 2026-12-22T17:29:04.872149Z agent=manual fireweed=0.3.1 playbook=5f856d6bcab308b9ff1a8a7c03b9d2547744112aba81dd30dea8f61ec8062b03 tests=666 failing=0 passing=664

