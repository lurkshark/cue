---
module: cue
phase: applied
run: 20261222T085902-0e8b43e66decd7a6047fef45
---

## Motivation

The agent and producer need an editable brief without two competing sources of truth.

## Interface

cue export REF PATH; cue import document PATH --id brief --base REV; cue history REF. Support brief, scene and voice text exports.

Use the retained cue.Run or cue.RunWith boundary. See cue-design.md §§ 3, 5, 10.

## Added

### CUE-016
Export MUST write the committed Markdown brief or round-trippable JSON card or scene to a fresh caller path and return its base revision. Editing that copy alone leaves the project unchanged. Refuse overwrites, protected project paths and path escapes through links.

### CUE-017
Import MUST atomically replace the long-form brief at an exact base, preserving structured intake facts, strategy, policy and unrelated documents. Reject stale, empty or malformed input. history MUST identify old and new revisions and show REF --at REV MUST recover prior content.

## Modified

## Removed

## Decisions

- Export returns the current project content `revision` as the value to pass to `--base`, including after an unrelated edit. A brief's `brief_revision` identifies its Markdown version for historical reads.
- `history brief` reports replacements in chronological order in `history`, with each replacement carrying `old_revision` and `new_revision` for the brief versions.
- Brief imports preserve nonblank UTF-8 Markdown verbatim, including line endings, and reject embedded NUL bytes.
- Reimporting identical Markdown at the current base reuses the project and brief revisions.
- Export requires an existing destination directory. Direct paths and the standard macOS `/tmp` and `/var` aliases are accepted.

## Notes

- The CGO-disabled evals compiled and produced fail-first results for CUE-016 and CUE-017. The current CLI returned `USAGE` for valid `export` calls for the brief, voice, and scene, and for a valid `import document` call at the current base.
- The CUE-001 through CUE-015 regression run passed with the expected pronunciation skip. `fireweed verify document-exchange` accepted the evals and reported the existing CUE-005 and CUE-013 case-count warnings. Both checks used `GOPROXY=off` and a temporary Go build cache.
- The implementation-writable `packages/cue/internal/entry/run.go` can route export, document import, history, and historical show. Destination validation and export can use `packages/cue/internal/project/project.go` and the existing document readers, with a new file under `internal/project` if needed. Brief replacement and history can use `setup.go` and `catalog.go`, and `scene_context.go` holds the setup-time strategy lookup. The retained `api.go` already supports these evals.
- The CUE-016 and CUE-017 evals, `go test ./... -count=1`, and `fireweed verify document-exchange` passed with CGO disabled, `GOPROXY=off`, and a temporary Go build cache. Fireweed reported the existing CUE-005 and CUE-013 case-count warnings.
- A CLI smoke test confirmed that an identical import preserves both revisions, two writers at the same base yield one commit and one stale-base diagnostic, and the original Markdown remains readable after the commit. It also confirmed rejection of a destination with a symlink followed by parent traversal.
## Audit

No findings; checked CUE-016, CUE-017
## Provenance

- evals 2026-12-22T09:03:00.771457Z agent=codex fireweed=0.3.1 playbook=5e05bacdae954379b468564c11429c5532016e26a7afbcd418f9bdb9441e151c tests=104 failing=18 passing=85
- audit 2026-12-22T09:03:19.928625Z agent=codex fireweed=0.3.1 playbook=af82dfbbb21a41a13c693f48de95ff7540e3b1a20f18c8f6a1a65e0106b7dc96 tests=0 failing=0 passing=0
- impl 2026-12-22T09:08:56.056378Z agent=codex fireweed=0.3.1 playbook=5f856d6bcab308b9ff1a8a7c03b9d2547744112aba81dd30dea8f61ec8062b03 tests=104 failing=0 passing=103

