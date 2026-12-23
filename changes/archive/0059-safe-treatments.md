---
module: cue
phase: applied
run: 20261222T235211-ceacb9f76195e24c5dec3288
---

## Motivation

A shared filter should act once on every dry bell and never confer editing permission.

## Interface

Hosted load, cue api treatments, cue run @builtin/review-joins --arg scene=ID. Use the same limits for files, stdin and named recipes.

Use the retained cue.Run or cue.RunWith boundary. See cue-design.md §§ 4, 10, 11.

## Added

### CUE-146
Provide pure setting factories with explicit imports. Load from project libraries only within their namespace. Reject cycles, traversal, symlink escapes, unknown versions, host effects at module load and dependencies beyond 16 libraries or 256 KiB. Calling the same factory twice MUST leave the original settings independent.

### CUE-147
Intersect declared, caller and mode capabilities for project.read, audio.render and project.edit. An import cannot widen privileges. A pinned review-joins built-in MUST list and audition actual join contexts without applying changes. Project recipes cannot shadow built-ins.

## Modified

## Removed

## Decisions

- The caller may narrow hosted capabilities with a JSON array in `CUE_HOST_CAPABILITIES` supplied by the host environment lookup. An unset value preserves the default CLI grant.
- The 256 KiB library limit counts the original bytes of each distinct direct or transitive dependency once. The separate program limit still covers the entry script and its dependencies.
- `cue api treatments` documents the existing `audio.treat` callable. `cue show @builtin/review-joins` exposes its pinned recipe source and digest using the existing recipe inspection fields.
- The built-in's preview returns one report containing the joins of the active scene performance edit in playback order, with its matching labeled audio handles in the same order. Each join reports its `start_frame` and `end_frame` and the audition's `output_start_frame` and `output_end_frame` on the 48 kHz edit clock, with equal join bounds for a plain cut.
- A malformed caller grant returns `INVALID_HOST_CAPABILITIES`. A change to the caller's effective restriction changes the apply request identity, and a run without `project.read` returns an empty impact summary.
- The built-in runs in preview mode and uses the existing 3,500 ms join audition window. New edits retain their splice boundaries, and earlier edits recover join positions from adjacent contributors in their stored timing map.

## Notes

- The six public-boundary evals use temporary projects, deterministic stereo fixtures, an injected clock, and an offline transport. They compare two independently configured treatments and the dry sound with exact stereo playback, exercise valid and invalid import graphs, and compare a committed crossfade and cut with the corresponding master PCM. The built-in replay uses a fresh process.
- `CGO_ENABLED=0 GOPROXY=off go test -json ./packages/cue/evals -run '^Test_CUE_(146|147)_' -count=1` compiled and produced runtime failures for both IDs. Five top-level evals failed and one passed. CUE-146 found the missing treatments topic, a render allowed at module initialization, and acceptance of 17 distinct libraries and 256 KiB plus one byte. CUE-147 found that narrowed caller grants allowed imported operations and that the built-in was unresolved. Factory independence, declared capability denials, and mode controls already passed.
- `CGO_ENABLED=0 GOPROXY=off fireweed verify safe-treatments` passed the evals phase with existing B02 case-count warnings for CUE-005, CUE-013, CUE-018, CUE-060, and CUE-117.
- The existing public facade compiles without a stub. Dependency limits and module initialization guards can extend `packages/cue/internal/hosted/recipe.go` and the hosted operation dispatch, with source reads in `packages/cue/internal/project/recipes.go`. Caller grants and built-in dispatch can extend `packages/cue/internal/entry/hosted.go` and `recipes.go`, with discovery in `packages/cue/internal/hosted/registry.go` and active edit context in `packages/cue/internal/project/performance_edit.go`.
- Implementation verification passed with `CGO_ENABLED=0 GOPROXY=off fireweed verify safe-treatments`. The six CUE-146 and CUE-147 evals passed, including exact stereo replay of both join contexts in a fresh process. The five existing B02 case-count warnings remain.
- A focused offline run also passed the hosted audio, splice, performance edit, proposal, review coverage, and recipe evals for CUE-083–085, CUE-092–104, and CUE-144–147. A locally built CLI returned a byte-identical apply retry with the same grant, rejected the narrowed retry with `RUN_KEY_CONFLICT`, rejected malformed grants and built-in apply mode, and exposed the pinned built-in through `show`.
## Audit

No findings; checked CUE-146, CUE-147
## Provenance

- evals 2026-12-23T00:01:24.499633Z agent=manual fireweed=0.3.1 playbook=5e05bacdae954379b468564c11429c5532016e26a7afbcd418f9bdb9441e151c tests=983 failing=16 passing=967
- audit 2026-12-23T00:01:49.888086Z agent=manual fireweed=0.3.1 playbook=af82dfbbb21a41a13c693f48de95ff7540e3b1a20f18c8f6a1a65e0106b7dc96 tests=0 failing=0 passing=0
- impl 2026-12-23T00:12:07.955613Z agent=manual fireweed=0.3.1 playbook=5f856d6bcab308b9ff1a8a7c03b9d2547744112aba81dd30dea8f61ec8062b03 tests=983 failing=0 passing=983

