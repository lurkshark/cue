---
module: cue
phase: impl
run: 20261222T090856-3373b73d8ad2b70aed76f30e
---

## Motivation

A new director has no transcript or external handbook. Discoverability must begin with the first commands.

## Interface

cue help [TOPIC], cue COMMAND --help, cue --help, cue next, cue status [SCENE].

Use the retained cue.Run or cue.RunWith boundary. See cue-design.md §§ 3, 5, 10.

## Added

### CUE-018
Root help MUST work without a project, describe discovery and creation and route to supported workflows. Topic and command --help MUST agree, show concrete argument shapes and valid examples and bypass dispatch even inside a broken project. Unknown topics suggest related valid entries.

### CUE-019
Each ready transition through source, interview, adaptation, casting and awaiting a recording MUST return one actionable next_args array, guidance explaining the next decision and actor, and any input placeholders. status MUST show ordered scene readiness and blockers without mutating progress. Additional commands MUST supply help as they land. Until recording import exists, explain the missing recording and offer the supported scene context action.

## Modified

## Removed

## Decisions

- When a draft has dialogue and delivery direction but still needs its first voice card, the casting action is `import voice`. The director assigns the imported voice in the scene document.
- `status SCENE` accepts a bare scene ID and reports that scene's readiness and blockers from the same committed state as project status.

## Notes

- The CGO-disabled evals compiled and failed first for CUE-018 and CUE-019. For CUE-018 the CLI returned usage without discovery guidance, concrete examples, or suggestions for `statsu` and `import scnee`. For CUE-019 an uncast draft led back to context, a ready scene's guidance omitted the missing recording, and `status z-ready` returned `USAGE`. Project status listed scenes in order but omitted their blockers.
- The CUE-001 through CUE-017 regression run passed. `fireweed verify workflow-help` accepted the evals and reported case-count warnings for CUE-005, CUE-013, and CUE-018. Verification used `CGO_ENABLED=0`, `GOPROXY=off`, and a temporary Go build cache.
- The implementation-writable `packages/cue/internal/entry/run.go` contains help dispatch, intake guidance, and status routing. `packages/cue/internal/project/setup.go`, `scene_store.go`, and `scene_input.go` can supply read-only readiness from the existing production snapshot and scene documents. The retained `packages/cue/api.go` already supports the evals.
## Audit

No findings; checked CUE-018, CUE-019
## Provenance

- evals 2026-12-22T09:15:01.312946Z agent=codex fireweed=0.3.1 playbook=5e05bacdae954379b468564c11429c5532016e26a7afbcd418f9bdb9441e151c tests=127 failing=7 passing=119
- audit 2026-12-22T09:15:28.542411Z agent=codex fireweed=0.3.1 playbook=af82dfbbb21a41a13c693f48de95ff7540e3b1a20f18c8f6a1a65e0106b7dc96 tests=0 failing=0 passing=0

