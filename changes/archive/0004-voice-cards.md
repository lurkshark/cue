---
module: cue
phase: applied
run: 20261222T083149-16725a2302c386935b780a1e
---

## Motivation

The keeper in Tomorrow’s Weather needed a narrator without an invented character.

## Interface

cue import voice FILE --id ID [--base REV], cue show voice:ID, cue status. JSON card with name, direction and optional character, fish_id.

Use the retained cue.Run or cue.RunWith boundary. See cue-design.md §§ 3, 5, 10.

## Added

### CUE-010
Creating a voice MUST accept a narrator with just name and direction and retain optional character notes and provider voice ID independently. Expose stable ID and card revision and list summaries separately from dialogue.

### CUE-011
Updating a card MUST require the current content revision, retain its stable identity and unrelated cards, and change revision only on semantic differences. Reject missing or stale bases, empty direction and unknown fields without changing stored data.

## Modified

## Removed

## Decisions

- Voice imports and `show voice:ID` return the stable `ref` and the card's `voice_revision` alongside the project's `revision`. The show response exposes the card fields at the top level.
- `status.voices` lists summaries in import order with `ref` and `voice_revision`. Full direction is available through `show voice:ID`.
- A new card may include `--base`. When supplied, it must match the current project revision. A card's `voice_revision` is the project revision that last changed that card.
- Card fields use exact JSON keys and string values. Duplicate keys are invalid. Omitted and empty optional strings represent the same card content.

## Notes

- The CGO-disabled evals ran with a writable Go build cache and `GOPROXY=off`. Both CUE-010 evals failed because valid voice imports returned `USAGE`. For CUE-011, a scoped `--base` invocation returned `USAGE` instead of `NO_PROJECT`, and the revision and rejection cases could not create their prerequisite cards. All earlier module evals passed.
- `fireweed verify voice-cards` accepted the fail-first results and reported the existing CUE-005 case-count warning.
- Both IDs can be implemented in the writable `packages/cue/internal/entry/run.go` and `packages/cue/internal/project/` files. The entry package can route voice import, show, and status and encode their results. The project package can validate cards and apply guarded updates through its catalog transactions. The retained `packages/cue/api.go` already supports the evals.
- `fireweed verify voice-cards` and `go test ./...` passed with CGO disabled and `GOPROXY=off`. The existing CUE-005 case-count warning remains.
- A local CLI smoke check confirmed that invalid cards and stale creation bases leave a fresh project unchanged. Concurrent creation at the same ID and concurrent updates from the same base each allowed exactly one commit.
## Audit

No findings; checked CUE-010, CUE-011
## Provenance

- evals 2026-12-22T08:35:54.318521Z agent=codex fireweed=0.3.1 playbook=5e05bacdae954379b468564c11429c5532016e26a7afbcd418f9bdb9441e151c tests=52 failing=4 passing=48
- audit 2026-12-22T08:36:17.713031Z agent=codex fireweed=0.3.1 playbook=af82dfbbb21a41a13c693f48de95ff7540e3b1a20f18c8f6a1a65e0106b7dc96 tests=0 failing=0 passing=0
- impl 2026-12-22T08:40:24.221885Z agent=codex fireweed=0.3.1 playbook=5f856d6bcab308b9ff1a8a7c03b9d2547744112aba81dd30dea8f61ec8062b03 tests=57 failing=0 passing=57

