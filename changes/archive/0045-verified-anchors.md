---
module: cue
phase: applied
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
- A point follows the first original frame at or after its time and must identify a frame before EOF. A line span can end at rounded-up EOF and includes the exact final frame.
- Placing a sound captures the current confirmed range and exact take identity. Updating a mark supplies new evidence for subsequent placements. Remove and recreate an existing placement to bind it to a different confirmation.
- Source offsets can be signed whole milliseconds as long as the resolved occurrence fits within the scene timeline. A changed mark advances the content revision and repeating the same mark reuses it.

## Notes

- The focused test run with CGO disabled and `GOPROXY=off` compiled and exercised the public facade with synthetic PCM. CUE-114 and the CUE-115 cases that need confirmed marks reached `cue mark` and failed with `USAGE`. The estimated-line case first verified that transcript timing was available, then failed because `Scene.place` rejects the `after` keyword.
- `CGO_ENABLED=0 GOPROXY=off fireweed verify verified-anchors` passed the evals phase and accepted the fail-first results. It reported the existing B02 case-count warnings for CUE-005, CUE-013, CUE-018, and CUE-060.
- Command routing and help can extend the implementation-writable `packages/cue/internal/entry/run.go` and `help.go`. The hosted bindings can extend `packages/cue/internal/hosted/placements.go` and `registry.go`. Mark storage, placement resolution, and impact can use the writable catalog and inspection files under `packages/cue/internal/project/`, including `placements.go`, `placement_store.go`, and `impact.go`. Existing edit maps under `packages/cue/internal/media/` carry the source and result spans. The retained facade builds without a stub.
- The focused offline public evals passed for CUE-112 through CUE-115, including exact stereo playback, staged and committed retiming, conflicting arguments, missing confirmation, cut or repeated anchors, and explicit remapping.
- An offline CLI smoke test used synthetic 44.1 kHz PCM to verify original-clock rounding, a negative output offset, the EOF point diagnostic, idempotent marks, confirmed voice comparison, and retained bindings after updating a mark. Switching to a different take with identical bytes flagged the anchored placements in `cue impact` and blocked final `render` and `master`. Applying a saved performance edit retimed the committed mix and left the prior mix playable.
- `CGO_ENABLED=0 GOPROXY=off fireweed verify verified-anchors` passed the implementation phase with the existing B02 case-count warnings for CUE-005, CUE-013, CUE-018, and CUE-060.

## Audit

No findings; checked CUE-114, CUE-115
## Provenance

- evals 2026-12-22T19:15:03.843968Z agent=manual fireweed=0.3.1 playbook=5e05bacdae954379b468564c11429c5532016e26a7afbcd418f9bdb9441e151c tests=768 failing=5 passing=761
- audit 2026-12-22T19:16:12.939487Z agent=codex fireweed=0.3.1 playbook=af82dfbbb21a41a13c693f48de95ff7540e3b1a20f18c8f6a1a65e0106b7dc96 tests=0 failing=0 passing=0
- impl 2026-12-22T19:27:14.333509Z agent=manual fireweed=0.3.1 playbook=5f856d6bcab308b9ff1a8a7c03b9d2547744112aba81dd30dea8f61ec8062b03 tests=777 failing=0 passing=777

