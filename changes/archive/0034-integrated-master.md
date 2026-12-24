---
audit_rounds: 1
module: cue
phase: applied
run: 20261222T153910-a701d30942e3ff5c0b3ec997
---

## Motivation

A recipe for correcting one integrated performance must remain usable from a short command.

## Interface

cue mix-check SCENE [DRAFT], cue audition SCENE DRAFT [JOIN], cue render SCENE [DRAFT], cue master SCENE. Draft JSON audio_sha256, ordered cuts with name, start_ms, end_ms, gap_before_ms, gain_db, crossfade_ms and optional tail_ms.

Use the retained cue.Run or cue.RunWith boundary. See cue-design.md §§ 4, 6, 8, 11.

## Added

### CUE-086
Check MUST validate the selected source digest and cut list, report decoded duration, named output spans, loud boundaries, peak and overloads without writing a master. Support repeated cuts, end_ms zero through EOF, independent pauses, trims and crossfades. Fail stale sources and invalid ranges.

### CUE-087
Audition MUST produce a bounded stereo window around the selected join with source and output clocks. render with a supplied draft MUST produce a separate preview artifact and manifest without changing selection. The same frames MUST match the full preview.

### CUE-088
master MUST render the active edit, defaulting to uncut audio, with stable PCM, provenance, peak and frame count. Reject clipped output with recovery guidance before finalizing. Preserve earlier renders and allow explicit export to a fresh file. No automatic publication.

## Modified

## Removed

## Decisions

- `gap_before_ms` inserts silence before the named cut, `crossfade_ms` overlaps the preceding audio with the start of the named cut, and `tail_ms` appends silence after the last cut. A cut ending at EOF includes the fractional final millisecond.
- `mix-check` reports `take`, `source_digest`, `source_sample_rate`, `source_frames`, and `source_duration_ms` for the decoded selection. Its 48 kHz stereo result reports `sample_rate`, `channels`, `frames`, `peak`, `overloads`, and `time_map.spans`, using the existing frame map with names on the source spans and source-clock `warnings.cut_frame` values for loud cut boundaries. Peak and overload measurements use the signal before PCM16 encoding.
- `audition` selects a join by the incoming cut name and defaults to the first join. The result identifies `join`, gives the absolute `output_start_frame` and `output_end_frame` on the 48 kHz output clock, and provides the intersecting `time_map.spans` in those same absolute coordinates. Stereo playback is at most 3,500 ms and uses an `audio_url` or a handle for the exact window.
- `render` and `master` return an exportable `ref`, the WAV byte `digest`, and a `manifest` with the mix report fields. A supplied draft gives a `preview` and `master` gives a `master` in `stage`. Use `cue export REF PATH` to copy either artifact to a fresh path.
- A draft digest mismatch or changed original uses `STALE_AUDIO_SOURCE` with the selected take as its subject. Invalid cut fields use `INVALID_MIX_DRAFT` with the cut name when known, an unknown join uses `INVALID_MIX_JOIN` with the join name, and an overload that prevents finalization uses `MIX_OVERLOAD` with corrective guidance.
- Cut names must be unique. A join can insert a gap or use a crossfade, and a crossfade cannot reuse frames already overlapped by the preceding join.
- `overloads` counts individual channel samples above full scale in absolute amplitude. Preview audio with overloads encodes those samples at the PCM16 limits.
- A render without a draft has stage `render`. All saved mixes use project-scoped `render:` references derived from the stage, manifest, and WAV digest.

## Notes

- `CGO_ENABLED=0 GOPROXY=off go test -v -count=1 ./packages/cue/evals -run '^Test_CUE_08[6-8]_'` compiled and reached the CLI with projects and recordings created through the public facade. Seven top-level evals failed with the existing `USAGE` diagnostic for the missing mix-check, audition, render, and master commands, with failures for each assigned ID.
- The CUE-088 committed-edit and overload-finalization scenario skips while `cue api Scene.set_edit` reports `API_SYMBOL_NOT_FOUND`. The queued stage-performance change supplies the public setup operation. The CUE-086 overload case already exercises a valid pair of repeated cuts whose equal-power overlap exceeds full scale, and CUE-088 separately exercises the uncut master, export, and persisted renders after a selection change.
- `CGO_ENABLED=0 GOPROXY=off fireweed verify integrated-master` passed the evals phase with the existing B02 case-count warnings for CUE-005, CUE-013, CUE-018, and CUE-060. `CGO_ENABLED=0 GOPROXY=off go test -count=1 ./... -skip '^Test_CUE_08[6-8]_'` passed.
- Implementation can add command dispatch and help in `packages/cue/internal/entry/run.go` and `help.go`, with command handlers alongside `listen.go`. PCM processing and maps can live alongside `packages/cue/internal/media/audio_splice.go`. Selection and immutable artifacts can use the implementation-writable `packages/cue/internal/project/` package alongside `recording_check.go`, `media_store.go`, and `export.go`. The retained facade already compiles and returns the fail-first diagnostics, so no stub is needed.
- The CUE-088 audit eval checks public `history` and `next` before finishing and after audition, draft render, active render, master and master export. It accepts an unpublished delivery in `next` and checks that no registration appears in project history. The targeted offline rerun compiled and reported eight top-level failures with the expected `USAGE` diagnostics across CUE-086 through CUE-088, including the new eval at its first audition. The committed-edit scenario still skips pending stage-performance.
- After the audit update, `CGO_ENABLED=0 GOPROXY=off fireweed verify integrated-master` passed the evals phase with the same four B02 warnings. The offline regression suite passed with `go test -count=1 ./... -skip '^Test_CUE_08[6-8]_'`.
- In implementation, the targeted offline CUE-086 through CUE-088 run passed all eight runnable evals. The committed-edit scenario still skips pending stage-performance. The full `CGO_ENABLED=0 GOPROXY=off go test -count=1 ./...` suite passed.
- A temporary offline Go test overlay exercised master finalization with repeated cuts and an overloaded equal-power crossfade. It confirmed the overload error at finalization, unchanged project files after rejection, and continued export of the earlier preview. The overlay was removed after the check.
- `CGO_ENABLED=0 GOPROXY=off fireweed verify integrated-master` passed the implementation phase with the same B02 case-count warnings for CUE-005, CUE-013, CUE-018, and CUE-060.

## Provenance

- evals 2026-12-22T15:46:34.570687Z agent=manual fireweed=0.3.1 playbook=5e05bacdae954379b468564c11429c5532016e26a7afbcd418f9bdb9441e151c tests=603 failing=14 passing=584
- audit 2026-12-22T15:48:21.835679Z agent=manual fireweed=0.3.1 playbook=af82dfbbb21a41a13c693f48de95ff7540e3b1a20f18c8f6a1a65e0106b7dc96 tests=0 failing=0 passing=0
- evals 2026-12-22T15:51:02.613433Z agent=manual fireweed=0.3.1 playbook=5e05bacdae954379b468564c11429c5532016e26a7afbcd418f9bdb9441e151c tests=604 failing=15 passing=584
- audit 2026-12-22T15:51:58.578162Z agent=codex fireweed=0.3.1 playbook=af82dfbbb21a41a13c693f48de95ff7540e3b1a20f18c8f6a1a65e0106b7dc96 tests=0 failing=0 passing=0
- impl 2026-12-22T16:00:00.274286Z agent=manual fireweed=0.3.1 playbook=5f856d6bcab308b9ff1a8a7c03b9d2547744112aba81dd30dea8f61ec8062b03 tests=604 failing=0 passing=599

## Audit

No findings; checked CUE-086, CUE-087, CUE-088
