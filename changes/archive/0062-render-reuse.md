---
audit_rounds: 1
module: cue
phase: applied
run: 20261223T011807-04ce70b537d5b230c0594d55
---

## Motivation

Repeated full renders made auditioning a small level adjustment expensive on Satampra.

## Interface

cue cache [--verify|--clear], cue program --check, CUE_NO_CACHE=1. Report dry chapter hits, misses and verified bytes.

Use the retained cue.Run or cue.RunWith boundary. See cue-design.md §§ 4, 10, 11.

## Added

### CUE-154
An identical second render in a fresh process MUST reuse verified artifacts without decoding every unchanged source. Key on exact media, edits, settings and renderer version. Recompute changed dependencies. The bypass path MUST independently reproduce complete output and chapter hashes.

### CUE-155
Verify MUST report corrupted entries. A hit with missing or corrupted data MUST recompute safely. Clear MUST affect only replaceable cache in the selected scope, never a delivery, original, proposal or ledger. Refuse destructive traversal and linked targets.

## Modified

## Removed

## Decisions

- Successful CLI program checks and renders report `cache.dry_hits`, `cache.dry_misses`, `cache.verified_bytes`, and `cache.dry_source_decoded_frames` for that invocation, outside the reproducible manifest. Verified bytes count reused artifact bytes, decoded frames count source or retained edit frames decoded to build dry chapters, and bypass counts each dry chapter as a miss with zero verified bytes.
- `cue cache` lists project-local dry artifacts under `entries`, with each artifact's `path` relative to the selected project root. `cue cache --verify` returns the expected inventory, labels each entry's `integrity` as `verified`, `corrupt`, or `missing`, and reports the total `verified_bytes` even when entries are damaged.
- The program dry cache key includes Cue's built-in renderer version and an optional renderer version tag from `CUE_RENDERER_VERSION` through the host environment lookup. The tag changes cache compatibility while leaving the audio and manifest unchanged.
- Cache entry paths identify 48 kHz stereo PCM16 artifacts and byte counts measure that stored PCM. Verification reconstructs the canonical WAV digest from the recorded frame count and the stored samples.

## Notes

- CUE-154 covers cold, fresh-process warm, and independent bypass renders with exact master and chapter hashes. It also exercises a byte-distinct recording with identical PCM, a changed cut, a placement level adjustment, and a source altered without changing its size or modification time. An eval-only overlay confirmed the existing render and editing paths used by these fixtures.
- The renderer-version eval changes only the injected `CUE_RENDERER_VERSION` value on the same project. It requires cold misses and warm hits at each version, with identical complete-program and chapter manifests across both versions.
- CUE-155 exercises same-size corruption and missing cache audio, checks that bypass leaves damaged entries untouched, and requires the next normal lookup to restore the expected audio. Explicit-scope clear must preserve another project's warm entries and the selected project's delivery, approved history, original recording, and frozen proposal playback. Destructive traversal operands and a symlink to the other project's marker must be refused.
- `CGO_ENABLED=0 GOPROXY=off go test ./packages/cue/evals -run '^Test_CUE_(154|155)_' -count=1 -v` compiled and produced five expected fail-first results. All three CUE-154 tests reached valid program manifests without cache metrics, and the renderer-version test confirmed matching manifests across its four invocations. Both CUE-155 tests reached the cache command and received `USAGE`.
- `CGO_ENABLED=0 GOPROXY=off fireweed verify render-reuse` passed the evals phase after the renderer-version test was added. Fireweed reported existing B02 case-count warnings for CUE-005, CUE-013, CUE-018, CUE-060, and CUE-117.
- Implementation can extend the disposable entry command and help files and the project program spool and chapter-loading paths in `program_artifact.go` and `program.go`. The retained facade already builds and dispatches its usage fallback, so no stub is needed.
- The first implementation verification exposed a CUE-136 regression. A cache WAV could have the exact bytes of a retained original, so the proposal fixture's byte-based search damaged the cache copy. Storing working PCM resolved the collision. The focused CUE-136, CUE-154, and CUE-155 evals passed after the correction.
- `CGO_ENABLED=0 GOPROXY=off fireweed verify render-reuse` passed implementation verification with 1,020 passing cases and two skipped cases. Fireweed reported the existing B02 warnings for CUE-005, CUE-013, CUE-018, CUE-060, and CUE-117.
- An offline CLI smoke check confirmed that clear refused a hard-linked cache entry and a symlinked cache directory, preserving the other project's marker. The project package also compiled for Windows amd64 with CGO disabled.

## Audit

No findings; checked CUE-154, CUE-155
## Provenance

- evals 2026-12-23T01:27:21.283755Z agent=manual fireweed=0.3.1 playbook=5e05bacdae954379b468564c11429c5532016e26a7afbcd418f9bdb9441e151c tests=1019 failing=4 passing=1013
- audit 2026-12-23T01:27:51.853204Z agent=manual fireweed=0.3.1 playbook=af82dfbbb21a41a13c693f48de95ff7540e3b1a20f18c8f6a1a65e0106b7dc96 tests=0 failing=0 passing=0
- evals 2026-12-23T01:32:41.732756Z agent=manual fireweed=0.3.1 playbook=5e05bacdae954379b468564c11429c5532016e26a7afbcd418f9bdb9441e151c tests=1020 failing=5 passing=1013
- audit 2026-12-23T01:33:11.77918Z agent=manual fireweed=0.3.1 playbook=af82dfbbb21a41a13c693f48de95ff7540e3b1a20f18c8f6a1a65e0106b7dc96 tests=0 failing=0 passing=0
- impl 2026-12-23T01:44:00.133205Z agent=manual fireweed=0.3.1 playbook=5f856d6bcab308b9ff1a8a7c03b9d2547744112aba81dd30dea8f61ec8062b03 tests=1022 failing=0 passing=1020

