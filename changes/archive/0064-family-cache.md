---
module: cue
phase: applied
run: 20261223T020941-1ac71aa9d0a195be0e756ff5
---

## Motivation

A saved working copy should benefit from a parent render without inheriting decisions from later revisions.

## Interface

cue cache in owner, connected and detached copies. Use cold and warm control runs across processes.

Use the retained cue.Run or cue.RunWith boundary. See cue-design.md §§ 4, 10, 11.

## Added

### CUE-159
Connected copies MUST reuse verified identical dry masters across processes, report cache ownership and leave approvals, current selections and proposal state private. A changed scene misses only its affected dependencies. Concurrent publishers MUST never expose partial entries.

### CUE-160
A missing or invalid share MUST fall back to safe local computation and report scope. A child clear MUST preserve the owner's cache. A detached copy and a full bypass MUST produce identical audio and retain access to local inputs.

## Modified

## Removed

## Decisions

- Cache reports expose `scope` and `owner_project`. A connected copy reports `family` and the cache owner's project ID. The owner and a copy using local fallback report `local` and their own project ID. The existing inventory paths remain relative to the selected project.
- A clear reports `local` and the selected project's ID because that operation is scoped to the selected project's replaceable cache.

## Notes

- `CGO_ENABLED=0 go test ./packages/cue/evals -run 'Test_CUE_(159|160)_' -count=1 -json` built successfully and reached fail-first assertions for both requirements. For CUE-159, the first connected child and a fresh sibling after four concurrent publishers each had zero dry hits and three misses. The publishers matched the bypass control, and the sampled inventories contained verified entries only. The corrupt-artifact control passed.
- For CUE-160, local computation worked with both a missing owner marker and a valid marker from the wrong project. The current command omitted `scope` and `owner_project` for fallback, clear, and detached operation. Child clear preserved the owner's warm inventory. Detached cold, warm, and bypass runs matched the connected control's program and chapter WAVs, and local take playback reproduced the original digests.
- `CGO_ENABLED=0 fireweed verify family-cache` passed evals verification with the existing B02 case-count warnings for CUE-005, CUE-013, CUE-018, CUE-060, and CUE-117.
- The retained facade already dispatches cache commands and renders. Implementation can extend `packages/cue/internal/project/program_cache.go` for cache selection, verification, and publication, `storage_family.go` in that directory for save lineage, and `packages/cue/internal/entry/run.go` and `help.go` for cache command results and guidance. The retained interface needs no stub.
- Implementation resolves the dry cache through saved lineage and keeps mixed chapter reuse and inventory paths local to the selected project. A record becomes visible only after its PCM is in place. Mixed chapter records point to a PCM version so concurrent readers can finish using the version they opened.
- `CGO_ENABLED=0 GOPROXY=off fireweed verify family-cache` passed implementation verification. It reported the existing B02 case-count warnings for CUE-005, CUE-013, CUE-018, CUE-060, and CUE-117.
- Focused offline evals for CUE-154 through CUE-160 passed, and the concurrent publisher eval passed 12 consecutive runs. A temporary retained-boundary smoke test confirmed shared warm reuse through two saves, local fallback for a linked owner cache and a missing ancestor marker, and scope reporting for warm and bypass runs.

## Audit

No findings; checked CUE-159, CUE-160
## Provenance

- evals 2026-12-23T02:18:11.13986Z agent=manual fireweed=0.3.1 playbook=5e05bacdae954379b468564c11429c5532016e26a7afbcd418f9bdb9441e151c tests=1038 failing=8 passing=1028
- audit 2026-12-23T02:18:37.313761Z agent=manual fireweed=0.3.1 playbook=af82dfbbb21a41a13c693f48de95ff7540e3b1a20f18c8f6a1a65e0106b7dc96 tests=0 failing=0 passing=0
- impl 2026-12-23T02:26:24.790427Z agent=manual fireweed=0.3.1 playbook=5f856d6bcab308b9ff1a8a7c03b9d2547744112aba81dd30dea8f61ec8062b03 tests=1038 failing=0 passing=1036

