---
audit_rounds: 1
module: cue
phase: applied
run: 20261222T084031-6e93e0b6372ed60d278ee3b6
---

## Motivation

A production needs a durable performance script for each ordered scene.

## Interface

cue add-scene ID SOURCE_REF; cue import scene FILE --id ID [--base REV]; cue show scene:ID; cue context ID. Accept JSON title, source ref, beat, notes, draft, location, cues and turns. For example, after creating the voice lina and source story, import this scene as 01.

```json
{"title":"The call","source":"source:story","beat":"Lina recognizes the signal","draft":false,"location":"relay","notes":"No score","cues":[{"id":"signal","kind":"sfx","description":"Low then high","duration_ms":1100},{"id":"reply","kind":"dialogue","voice":"lina","text":"Are you still there?"}],"turns":[{"cue":"reply","delivery":"Quietly"}]}
```

Use cue retire scene:ID --base REV --reason TEXT and cue restore scene:ID --base REV --reason TEXT. Retire a middle chapter and an unfinished draft in separate trials. Reopen each project before restoring. Check active order, retained documents and stale-base rejection.

Use the retained cue.Run or cue.RunWith boundary. See cue-design.md §§ 3, 5, 10.

## Added

### CUE-012
add-scene MUST append a unique draft citing an existing source. Import of the documented JSON shape MUST fill a draft or append a new scene, maintain playback order on replacement and require the current base for replacement of authored material. Show the exact ordered document and stable cue IDs on reopen.

### CUE-013
A ready scene MUST have a title, source, beat, at least one dialogue cue with voice and canonical text, and one turn with delivery per spoken cue. Reject unresolved voices, duplicated IDs, extra turns and missing deliveries with the offending subject. Drafts may be incomplete and MUST be marked as such.

### CUE-014
Accept pause, sfx, ambience and music cues with description text and positive duration_ms, optional nonnegative start_ms, without assigning speech. context MUST combine the brief, cited text, beat, notes, pronunciation entries when present, only used voices, timed cues and strategy guidance. Leave other scenes untouched on edits.

### CUE-015
A director MUST be able to retire and restore a scene at the current revision with a recorded reason. Preserve its ID, script, history and place in the source order. Show retired scenes separately. Exclude them from active work and next. Reject stale bases, duplicate transitions and reuse of a retired ID. Restoring a draft brings back its blockers.

## Modified

## Removed

## Decisions

- `show scene:ID` exposes the scene document fields alongside `ref`. `status.scenes` lists active scene summaries in playback order and `status.retired_scenes` lists retired scene summaries.
- Scene base checks use the current project content revision. A stale base returns `STALE_SCENE_BASE` for imports and membership changes.
- Unresolved voice diagnostics name the voice identifier in `error.subject`. Duplicate cues, extra turns, and missing deliveries name the affected cue there.
- Scene context includes ordered timed cues in `cues` and used voice cards in `voices`. It identifies the selected strategy by its versioned name.
- Scene context exposes recorded pronunciations in `pronunciations` as objects with `term` and `reading` fields.
- Scene reads expose chronological membership events in `history`. Each event records the `action` (`retire` or `restore`), resulting `revision`, and supplied `reason`.
- An imported draft may omit its source. If a scene already occupies `01` when setup first freezes the brief, setup preserves that scene.
- An import with the current base reuses the current revision when the scene document is identical.
- Scene context uses the strategy captured when setup froze the brief. Voice cards appear in order of first use.

## Notes

- The CGO-disabled evals compiled and produced fail-first results for CUE-012 through CUE-015. The current implementation returned `USAGE` for a valid `add-scene`, the prerequisite `import scene` calls, and retirement of the opening draft created by `setup`.
- `fireweed verify scene-book` accepted the fail-first results with the existing CUE-005 case-count warning. The CUE-001 through CUE-011 evals passed separately. Both checks used a writable temporary Go build cache and `GOPROXY=off`.
- The context evals exercise both strategies using state created through public commands. The pronunciation eval records a reading with `cue terms`, reopens the project, checks the exact term and reading in context, and verifies that the canonical script is preserved. It skips while `cue help terms` reports `USAGE` because reading-glossary introduces that public command.
- After the audit follow-up, `fireweed verify scene-book` accepted the fail-first evals and reported the existing CUE-005 case-count warning. CUE-001 through CUE-011 passed, and the focused pronunciation eval reported its expected skip. These checks ran with CGO disabled and `GOPROXY=off`.
- The writable `packages/cue/internal/entry/run.go` can route the new commands and expose their results. The writable `packages/cue/internal/project/setup.go` and `catalog.go` contain the scene lookups, production state, and transaction support. Scene validation, context, and membership logic can live in writable files under `packages/cue/internal/project/`. The retained API already supports these evals.
- Implementation passed `go test ./...` and `fireweed verify scene-book` with CGO disabled and `GOPROXY=off`. Fireweed reported case-count warnings for CUE-005 and CUE-013. The public pronunciation eval skips until reading-glossary adds `cue terms`.
- An offline CLI smoke check reopened a legacy opening draft, retired and restored it, checked the frozen strategy and read a seeded pronunciation entry. Competing imports using the same base produced one successful draft and one `STALE_SCENE_BASE` rejection.
## Provenance

- evals 2026-12-22T08:47:34.448088Z agent=codex fireweed=0.3.1 playbook=5e05bacdae954379b468564c11429c5532016e26a7afbcd418f9bdb9441e151c tests=65 failing=8 passing=57
- audit 2026-12-22T08:49:48.804378Z agent=manual fireweed=0.3.1 playbook=af82dfbbb21a41a13c693f48de95ff7540e3b1a20f18c8f6a1a65e0106b7dc96 tests=0 failing=0 passing=0
- evals 2026-12-22T08:51:58.763598Z agent=codex fireweed=0.3.1 playbook=5e05bacdae954379b468564c11429c5532016e26a7afbcd418f9bdb9441e151c tests=66 failing=8 passing=57
- audit 2026-12-22T08:52:40.90596Z agent=codex fireweed=0.3.1 playbook=af82dfbbb21a41a13c693f48de95ff7540e3b1a20f18c8f6a1a65e0106b7dc96 tests=0 failing=0 passing=0
- impl 2026-12-22T08:59:02.535207Z agent=codex fireweed=0.3.1 playbook=5f856d6bcab308b9ff1a8a7c03b9d2547744112aba81dd30dea8f61ec8062b03 tests=86 failing=0 passing=85

## Audit

No findings; checked CUE-012, CUE-013, CUE-014, CUE-015
