---
module: cue
phase: impl
run: 20261223T033209-987ce4dff145e60dd66ce426
---

## Motivation

A producer needs to know how to write model-facing direction and maintain the brief over a long story.

## Interface

cue help adapt, cue help direct, cue context SCENE, cue prompts SCENE. Supply integrated and layered examples.

Use the retained cue.Run or cue.RunWith boundary. See cue-design.md §§ 5, 9–11.

## Added

### CUE-169
Guidance MUST walk a director from fidelity, duration, voices, recurring motifs and pronunciation through source excerpts, audible action, named speakers and location continuity. Distinguish a faithful reading from dramatization. Include a concrete example of adapting a visual action for the ear.

### CUE-170
Context MUST explain the selected adapter's prompt structure, inline acting notes, timing, effects, prohibited markup and attachment rules. Show one valid example and one correction for the current layout. Changing only the agent guidance MUST affect the next context without inserting guidance in the model request.

## Modified

## Removed

## Decisions

## Notes

- `CGO_ENABLED=0 GOPROXY=off go test ./packages/cue/evals -run '^Test_CUE_(169|170)_' -count=1 -v` built and produced fail-first evidence for both IDs. `cue help adapt` returned `USAGE` for CUE-169. `cue help direct` returned `USAGE` and both pinned draft contexts lacked adapter instruction and examples for CUE-170.
- The guidance-only revision checks passed for both layouts. They activated a new strategy version through the public API and observed the new coaching in the next context, identical ordered model inputs and request digests, and prompt receipts free of both coaching strings. The tests use synthetic local WAVs where needed and the injected offline transport for prompt and plan inspection.
- The prose evals check guide concepts and example syntax with flexible wording. The implementation-writable entry points are `packages/cue/internal/entry/help.go` for the help topics and `packages/cue/internal/project/scene_context.go` for adapter guidance, with room for a disposable guide file alongside either. The retained `RunWith` interface already supports the evals.
- `CGO_ENABLED=0 GOPROXY=off fireweed verify direction-guides` passed the evals phase with existing B02 case-count warnings for CUE-005, CUE-013, CUE-018, CUE-060, and CUE-117.
## Audit

No findings; checked CUE-169, CUE-170
## Provenance

- evals 2026-12-23T03:40:21.453545Z agent=manual fireweed=0.3.1 playbook=5e05bacdae954379b468564c11429c5532016e26a7afbcd418f9bdb9441e151c tests=1097 failing=5 passing=1090
- audit 2026-12-23T03:40:50.251825Z agent=manual fireweed=0.3.1 playbook=af82dfbbb21a41a13c693f48de95ff7540e3b1a20f18c8f6a1a65e0106b7dc96 tests=0 failing=0 passing=0

