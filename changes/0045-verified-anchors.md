---
module: cue
phase: impl
run: 20261222T190918-5a4caa280f36f80353f14b2c
---

## Motivation

A later dialogue cut moved an effect that should follow a spoken line. A fixed clock cue should stay put.

## Interface

cue mark TAKE CUE START_MS END_MS --sha HASH; scene.place after a line or at a named source marker, offset_ms optional. Use cue impact or project.impact().

Use the retained cue.Run or cue.RunWith boundary. See cue-design.md §§ 6–9.

## Added

### CUE-114
Persist manual confirmed line spans and named point markers in the original clock. Resolve an after-line placement from the confirmed end plus offset. Source-anchored placements MUST follow retained material through edits. Timeline placements MUST remain fixed. Report the resolved output clock for each.

### CUE-115
Reject conflicting anchors. Estimates alone never establish confirmation. Missing, partially cut, removed or duplicated anchors and changed takes MUST flag the affected placement, block final rendering and preserve the last good result until explicitly remapped.

## Modified

## Removed

## Decisions

- In `cue mark`, a dialogue cue ID takes a nonempty half-open span. Equal start and end with a distinct marker name records a point on that take for `take.marker(name)`. A digest mismatch returns `STALE_AUDIO_SOURCE` for the take.
- Apply `offset_ms` after mapping the verified source position onto the output clock. Use the existing `start_frame`, `direct_end_frame`, and `end_frame` fields for resolved placement positions on the 48 kHz scene clock.
- `project.impact().summary()` exposes unresolved entries in `unresolved_placements`, with `scene` as the scene ref, `placement` as the bare ID, and a `reason`. A conflicting placement call uses `INVALID_PLACEMENT`. Rendering with an unresolved anchor uses `UNRESOLVED_PLACEMENT_ANCHOR` with an affected placement ID as the subject.

## Notes

- The focused test run with CGO disabled and `GOPROXY=off` compiled and exercised the public facade with synthetic PCM. CUE-114 and the CUE-115 cases that need confirmed marks reached `cue mark` and failed with `USAGE`. The estimated-line case first verified that transcript timing was available, then failed because `Scene.place` rejects the `after` keyword.
- `CGO_ENABLED=0 GOPROXY=off fireweed verify verified-anchors` passed the evals phase and accepted the fail-first results. It reported the existing B02 case-count warnings for CUE-005, CUE-013, CUE-018, and CUE-060.
- Command routing and help can extend the implementation-writable `packages/cue/internal/entry/run.go` and `help.go`. The hosted bindings can extend `packages/cue/internal/hosted/placements.go` and `registry.go`. Mark storage, placement resolution, and impact can use the writable catalog and inspection files under `packages/cue/internal/project/`, including `placements.go`, `placement_store.go`, and `impact.go`. Existing edit maps under `packages/cue/internal/media/` carry the source and result spans. The retained facade builds without a stub.
## Audit

No findings; checked CUE-114, CUE-115
## Provenance

- evals 2026-12-22T19:15:03.843968Z agent=manual fireweed=0.3.1 playbook=5e05bacdae954379b468564c11429c5532016e26a7afbcd418f9bdb9441e151c tests=768 failing=5 passing=761
- audit 2026-12-22T19:16:12.939487Z agent=codex fireweed=0.3.1 playbook=af82dfbbb21a41a13c693f48de95ff7540e3b1a20f18c8f6a1a65e0106b7dc96 tests=0 failing=0 passing=0

