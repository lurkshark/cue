---
audit_rounds: 1
module: cue
phase: applied
run: 20261222T184021-83a46c5c360c11d5466fa8ab
---

## Motivation

A recurring signal needs a shared dry asset with independent decisions per occurrence.

## Interface

scene.place(audio,id=...,at_ms=...,anchor="timeline",...), scene.placement(id), scene.placements(sound_id), scene.mix.render(). Expose placement metadata through show scene:ID.

Use the retained cue.Run or cue.RunWith boundary. See cue-design.md §§ 6–9.

## Added

### CUE-112
Place one sound repeatedly, sum overlaps at exact scene frames, support trim, fades, gain, pan and acoustic settings independently per occurrence and extend duration through the final decay. Host inspection MUST expose resolved spans, location, gains and dry identity.

### CUE-113
adjust_gain adds dB, set_gain replaces it. Replace or remove one placement without altering siblings. Apply MUST change only relevant mix and review identities. Reject duplicate placement IDs, invalid settings and overload at final encoding. Keep earlier playable results. When a placement replaces or masks disputed audio, require the same affected-issue check on commit.

## Modified

## Removed

## Decisions

- Placement settings reuse the room-treatment keywords. `trim_start_ms` and `trim_end_ms` count inward from the dry asset's ends before treatment. `placement.replace(audio)` keeps the ID and occurrence settings, and `placement.remove()` removes that occurrence.
- Hosted placement reports and the `placements` array in `cue show scene:ID` expose the same metadata in placement order, including `anchor`, `gain_db`, and `pan`. `sound_id` and `dry_digest` identify the asset, `source_start_frame` and `source_end_frame` describe its trimmed span, and `start_frame`, `direct_end_frame`, and `end_frame` describe the half-open placement and tail on the 48 kHz scene timeline.
- Scene status exposes the current placement mix in `review` with stage `mix`. Its stable reference works with `cue review` and `cue listen`, and superseded mix references remain playable after audition handles expire.
- Duplicate placement IDs and invalid placement settings use `INVALID_PLACEMENT` with the bare placement ID as subject, and final mix overload uses `MIX_OVERLOAD` with the scene reference as subject. Placement repairs use the existing issue diagnostics and `project.link_repair(id, version)`.
- Placements take the whole dry `project.sound(id).audio` value. Each occurrence applies its own trims to that value. Explicit mix rendering and apply both check overload after summing the performance and all placements.
- A net change to the occurrence settings creates a new mix review reference even if cancellation produces identical WAV bytes. The scene approval includes the committed mix identity. Removing the final occurrence leaves a performance-only mix when the scene has a performance.

## Notes

- The focused CGO-disabled evals compiled and reached `cue.RunWith` using synthetic stereo PCM and offline transport. CUE-112 and CUE-113 got `SCRIPT_FAILED` at their first valid `scene.place` call because the `Scene` type lacks that method.
- `CGO_ENABLED=0 GOPROXY=off fireweed verify scene-placements` passed the evals phase with 749 passes, two skips, and four expected fail-first cases. Existing B02 case-count warnings remain for CUE-005, CUE-013, CUE-018, and CUE-060.
- The implementation-writable hosted bindings are in `packages/cue/internal/hosted/registry.go` and `performance_edit.go`. Placement staging, persistence, authority and review can use `packages/cue/internal/project/working_copy.go`, `run_commit.go`, `repair.go`, `scene_status.go`, and `review.go`. Scene inspection and playback route through `packages/cue/internal/entry/run.go` and `listen.go`. The writable `packages/cue/internal/media/treatment.go` and `mix.go` contain the existing treatment and PCM mix logic. The retained public facade supplied fail-first evidence without a stub.
- The CUE-113 audit follow-up exercises a disputed interval directly under the placement with no reflections and retains the separate reflection-tail case. Both assert that an unlinked apply fails atomically and that apply succeeds with the current authorized repair link.
- The focused CGO-disabled, offline run compiled and reached `cue.RunWith`. All five placement evals failed at the missing `scene.place` method. In both authorization cases, the unlinked apply returned `SCRIPT_FAILED` before it could return `INVALID_REPAIR_LINK`. `CGO_ENABLED=0 GOPROXY=off fireweed verify scene-placements` passed the evals phase with the same four B02 warnings.
- `CGO_ENABLED=0 GOPROXY=off fireweed verify scene-placements` passed the impl phase with 761 passing cases and two skips, including 12 passing CUE-112 and CUE-113 cases. Existing B02 case-count warnings remain for CUE-005, CUE-013, CUE-018, and CUE-060.
- An offline CLI smoke check with generated stereo PCM exported a committed mix review page, recovered its heard report from history, verified a linked placement repair, and verified a fresh mix after a later gain change reopened the check.

## Provenance

- evals 2026-12-22T18:47:46.839795Z agent=manual fireweed=0.3.1 playbook=5e05bacdae954379b468564c11429c5532016e26a7afbcd418f9bdb9441e151c tests=755 failing=4 passing=749
- audit 2026-12-22T18:49:57.348863Z agent=manual fireweed=0.3.1 playbook=af82dfbbb21a41a13c693f48de95ff7540e3b1a20f18c8f6a1a65e0106b7dc96 tests=0 failing=0 passing=0
- evals 2026-12-22T18:52:57.338156Z agent=manual fireweed=0.3.1 playbook=5e05bacdae954379b468564c11429c5532016e26a7afbcd418f9bdb9441e151c tests=756 failing=5 passing=749
- audit 2026-12-22T18:54:25.269101Z agent=codex fireweed=0.3.1 playbook=af82dfbbb21a41a13c693f48de95ff7540e3b1a20f18c8f6a1a65e0106b7dc96 tests=0 failing=0 passing=0
- impl 2026-12-22T19:09:18.108844Z agent=manual fireweed=0.3.1 playbook=5f856d6bcab308b9ff1a8a7c03b9d2547744112aba81dd30dea8f61ec8062b03 tests=763 failing=0 passing=761

## Audit

No findings; checked CUE-112, CUE-113
