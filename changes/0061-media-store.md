---
module: cue
phase: impl
run: 20261223T005800-5d3f0c8b0bf40a89e51b73d6
---

## Motivation

Repeated production copies should share original audio while preserving recovery from a damaged working file.

## Interface

cue storage [--verify], cue storage --export PATH --out NEW_FILE. Use two related copies and a detached copy.

Use the retained cue.Run or cue.RunWith boundary. See cue-design.md §§ 4, 10, 11.

## Added

### CUE-152
Deduplicate matching immutable audio by verified digest across related saves. Report logical bytes, distinct objects, membership and integrity. Modifying a working file MUST NOT change another copy or the recovery source. Detect missing, substituted and corrupted members explicitly.

### CUE-153
Export exactly a listed verified object by its recorded path without overwriting an existing file. Reject traversal, linked paths and corrupt objects. Offline detached copies MUST continue with local media and report when shared recovery is unavailable. Detaching a copy MUST retain local access to cited evidence and proposal playback, subject to the original expiry and integrity checks.

## Modified

## Removed

## Decisions

- An attached project's `storage` inventory covers the related save family. It reports `logical_bytes` as the sum of recorded sizes across member paths, `distinct_objects` as the number of distinct recorded digests, and `shared_recovery_available` as a boolean.
- Each entry in `objects` gives the lowercase `digest`, recorded `bytes`, and the `path` relative to the original family root that `storage --export` accepts verbatim. Its `members` give each copy's `project` identity and a `path` relative to that project's root.
- `storage --verify` includes the full expected inventory even when it finds damage and gives `integrity` for both objects and members. Matching bytes are `verified`, absent paths are `missing`, bytes matching another inventoried digest at a member path are `substituted`, and other digest mismatches are `corrupt`.
- A detached project reports `shared_recovery_available: false` when it cannot reach the family store and continues to inventory and verify its local members.

## Notes

- The CUE-152 eval saves two generations and adds a second recording between saves. It checks both membership sets and byte counts, removes or overwrites one working file in turn, and verifies that the other copies and the recovery object retain their exact bytes. It exports the intact object and restores the damaged file.
- The CUE-153 evals check exact export, refusals for existing destinations, unlisted objects, traversal, symlinked paths and corrupted recovery bytes, and the absence of partial outputs. The detached fixture moves outside its family and makes the family and old caches inaccessible. It checks cited raw and edited evidence, retained auditions, both frozen proposal windows, original deadlines, rejection of an expired apply, and rejection of altered local evidence.
- `CGO_ENABLED=0 GOPROXY=off go test ./packages/cue/evals -run '^Test_CUE_(152|153)_' -count=1 -v` compiled and produced three expected fail-first results. All three reached `cue storage` and got `USAGE` because that command is not dispatched. The detached fixture had already replayed its local evidence and checked the original deadlines before reaching storage verification.
- `CGO_ENABLED=0 GOPROXY=off fireweed verify media-store` passed the evals phase. It reported the existing B02 case-count warnings for CUE-005, CUE-013, CUE-018, CUE-060, and CUE-117.
- The public facade builds with its existing dispatch fallback. Implementation can extend `packages/cue/internal/entry/run.go` and `help.go` for the command, `packages/cue/internal/project/save_copy.go` and `save_evidence.go` for family enrollment, and the writable project media and export code for verification and recovery. The retained interface needs no stub.
## Audit

No findings; checked CUE-152, CUE-153
## Provenance

- evals 2026-12-23T01:06:10.57929Z agent=manual fireweed=0.3.1 playbook=5e05bacdae954379b468564c11429c5532016e26a7afbcd418f9bdb9441e151c tests=1004 failing=3 passing=999
- audit 2026-12-23T01:06:38.627725Z agent=manual fireweed=0.3.1 playbook=af82dfbbb21a41a13c693f48de95ff7540e3b1a20f18c8f6a1a65e0106b7dc96 tests=0 failing=0 passing=0

