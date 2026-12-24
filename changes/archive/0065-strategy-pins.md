---
audit_rounds: 1
module: cue
phase: applied
run: 20261223T022950-bdb8a3906534dbbf7fd62e43
---

## Motivation

A layered project can change its effects model without rewriting dialogue. A director needs model guidance at the moment of direction.

## Interface

cue strategies, cue show strategy:ID, cue import strategy FILE --id NAME@N, cue impact strategy ID, project.set_strategy(ID). JSON version, layout, guidance, performance, optional sfx and ambience routes.

Use the retained cue.Run or cue.RunWith boundary. See cue-design.md §§ 5, 9–11.

## Added

### CUE-161
Cue MUST ship versioned integrated-scene@1 and layered-scene@1 via OpenRouter and integrated-fal@1 and layered-fal@1 with Seed jobs routed through fal. List layout, cost basis, reference requirements, limitations and agent guidance during intake. Let custom definitions work without rebuilding the binary. Pin the chosen definition to the project.

### CUE-162
Cue MUST validate route adapter, via, model, supplier and required placeholders. Integrated Seed uses cast, sounds and notes fields. Layered Drama uses direction, delivery and reading. Seed sound uses seconds and description. Reject missing, duplicated, unsupported fields, mixed layouts, unsafe paths and mutation of an existing version. Treat guidance as data.

### CUE-163
Preview and activate a new version without changing canonical cues, source, voice IDs or prior selections. Detect missing bindings and changes to effective job dependencies. Guidance alone MUST NOT force regeneration. Never execute a project strategy or contact a service during selection.

## Modified

## Removed

## Decisions

- `strategies` can list built-ins outside a project. Its `strategies` rows and the strategy-choice `next` receipt use `ref`, `layout`, `cost_basis`, `reference_requirements`, `limitations`, and `guidance`. `show strategy:ID` returns the full definition at the top level with its `ref`.
- The JSON `version` is the definition format version, currently 1. The positive integer after `@` versions the named definition. Imports register project-local definitions under bare `NAME@N` IDs and resolve the input file from the caller's directory.
- Routes use `adapter`, `via`, `model`, `supplier`, and `template`. The adapters are `seed-scene`, `drama`, and `seed-sound`. Templates use literal `{{field}}` placeholders. The offline fixtures use the model IDs from the wire-inputs change and the supplier identifiers `bytedance` and `fish-audio`.
- An equivalent definition imported under the same ID is idempotent. Invalid definitions and IDs return `INVALID_STRATEGY`. Attempts to replace a registered definition or built-in return `STRATEGY_VERSION_CONFLICT` with the versioned ID as the subject.
- Strategy impact uses the existing recording dependency report and exposes missing bindings in `impact.missing_bindings` with `scene`, `job`, `voice`, and `field`. Scene and voice use catalog references. A missing Drama voice binding reports `fish_id` and can be supplied after selecting the strategy.
- Registering a strategy version adds it to the project's catalog at the current content revision. Selecting a different version changes the content revision.
- Strategy impact reports an absent or withdrawn Seed generation permission under `generation_reference`. Layered sound cues still have local recording jobs when their optional generation route is absent.

## Notes

- `CGO_ENABLED=0 GOPROXY=off go test ./packages/cue/evals -run '^Test_CUE_(161|162|163)_' -count=1 -v` compiled and reached fail-first assertions for all three IDs. For CUE-161, `strategies` and custom import returned `USAGE`, and intake lacked the strategy rows. For CUE-162, invalid strategy definitions returned `USAGE` instead of the validation diagnostic, and the valid import control was rejected. For CUE-163, both impact paths omitted the missing `fish_id` for the dispatcher in scene 01. The bound-voice control passed. The custom activation test stopped at the first unsupported import.
- The evals use the retained command boundary, synthetic WAVs, and an injected transport that fails the test on any attempted request. The existing interview, strategy impact, and staged layout-switch controls passed in a separate CGO-disabled run.
- `CGO_ENABLED=0 GOPROXY=off fireweed verify strategy-pins` passed evals verification with existing B02 case-count warnings for CUE-005, CUE-013, CUE-018, CUE-060, and CUE-117.
- Implementation-writable command dispatch and help are in `packages/cue/internal/entry/run.go` and `help.go`. Definition storage and validation can live in a new disposable file under `packages/cue/internal/project/` beside `catalog.go`. Intake and pinning connect to `interview.go`, `setup.go`, and `scene_context.go`. Layout and impact connect to `recording_check.go`, `impact.go`, `approval.go`, and `script_authoring.go` in that package. Hosted dispatch already enters through `packages/cue/internal/hosted/script_authoring.go`. The retained facade needs no stub.
- Added individual CUE-162 import cases for missing `sounds` and `notes` in integrated Seed, `direction` and `delivery` in Drama, and `description` in both Seed sound routes. The focused CGO-disabled offline run reached all six assertions and returned `USAGE` instead of `INVALID_STRATEGY` for each case. CUE-161 and CUE-163 still reached their fail-first assertions. The existing CUE-007, CUE-009, CUE-057 strategy impact, and CUE-080 strategy change controls passed.
- After the audit additions, `CGO_ENABLED=0 GOPROXY=off fireweed verify strategy-pins` passed the evals phase with the same five B02 case-count warnings.
- All six focused CUE-161–163 evals passed with CGO disabled and the injected offline transport. CLI and hosted previews agreed, guidance-only activation preserved take approvals, and changing an effect's route or template affected only its job.
- `CGO_ENABLED=0 GOPROXY=off fireweed verify strategy-pins` passed the implementation phase with the same five B02 case-count warnings.
- An offline CLI smoke check verified that a fresh project can register a custom strategy at its initial revision, rejects a linked definition file, presents the registered version during intake, and preserves the pinned definition in a saved copy after removal of the original JSON.
## Audit

No findings; checked CUE-161, CUE-162, CUE-163
## Provenance

- evals 2026-12-23T02:39:28.00026Z agent=manual fireweed=0.3.1 playbook=5e05bacdae954379b468564c11429c5532016e26a7afbcd418f9bdb9441e151c tests=1049 failing=11 passing=1036
- audit 2026-12-23T02:40:11.468564Z agent=manual fireweed=0.3.1 playbook=af82dfbbb21a41a13c693f48de95ff7540e3b1a20f18c8f6a1a65e0106b7dc96 tests=0 failing=0 passing=0
- evals 2026-12-23T02:44:29.471772Z agent=manual fireweed=0.3.1 playbook=5e05bacdae954379b468564c11429c5532016e26a7afbcd418f9bdb9441e151c tests=1049 failing=11 passing=1036
- audit 2026-12-23T02:44:55.136175Z agent=manual fireweed=0.3.1 playbook=af82dfbbb21a41a13c693f48de95ff7540e3b1a20f18c8f6a1a65e0106b7dc96 tests=0 failing=0 passing=0
- impl 2026-12-23T02:52:54.101085Z agent=manual fireweed=0.3.1 playbook=5f856d6bcab308b9ff1a8a7c03b9d2547744112aba81dd30dea8f61ec8062b03 tests=1052 failing=0 passing=1050

