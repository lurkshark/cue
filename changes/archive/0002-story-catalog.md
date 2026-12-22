---
module: cue
phase: applied
run: 20261222T080720-ea9264412f935758f0a6de00
---

## Motivation

An agent adapting several passages needs stable source citations even after files move.

## Interface

cue import source PATH --id ID, cue show source:ID, cue status. IDs start with an ASCII letter or digit followed by letters, digits, underscores or hyphens.

Use the retained cue.Run or cue.RunWith boundary. See cue-design.md §§ 3, 5, 10.

## Added

### CUE-004
Import MUST store exact nonempty UTF-8 bytes from a caller-relative or absolute file, return source ref, digest and new revision, and show MUST return that text and digest after removal of the input. Preserve Unicode and line endings. Never execute source text.

### CUE-005
status MUST list source summaries in import order without bodies. A byte-identical repeated import to the same ID reuses its ref and revision. Reject changed bytes at that ID, invalid IDs, missing files and invalid UTF-8 with distinct actionable diagnostics and no partial write.

### CUE-006
next with a source and no answers MUST lead with the first creative question, naming the source, and explain how to supply adaptation intent before choosing any model. The same project scope rules as next apply to every project command.

## Modified

## Removed

## Decisions

- Source digests use lowercase SHA-256 over the original bytes. Import returns `ref` and `digest`, show returns `text` and `digest`, and status exposes a `sources` array with a `ref` for each summary.
- When several sources are available, `next` starts with the first imported source and asks for a working title for its adaptation. It directs the caller to share adaptation intent in the producer conversation.

## Notes

- The CGO-disabled module suite compiled and ran with a writable temporary Go build cache and module downloads disabled. CUE-004 failed when both import path forms returned `USAGE`. CUE-005 failed when `status` in a newly initialized project returned `USAGE`. CUE-006 failed when `import`, `show`, and `status` returned `USAGE` in place of `NO_PROJECT` or `INVALID_PROJECT`. The creative intake eval also stopped at its required source import. All existing CUE-001 through CUE-003 evals passed.
- `fireweed verify story-catalog` accepted the fail-first results for all three IDs.
- Implementation can replace the command dispatch and intake guidance in `packages/cue/internal/entry/run.go` and extend project resolution, revision persistence, and source catalog storage in `packages/cue/internal/project/project.go` or new files under `packages/cue/internal/`. The retained public interface already supports the evals.
- Implementation verification passed with `CGO_ENABLED=0` and module downloads disabled. `fireweed verify story-catalog` reported the existing CUE-005 case-count warning and accepted the implementation. The repository-wide Go tests passed.
- An offline CLI smoke check ran 18 parallel imports into one project and observed seven committed sources. It verified identical retries shared a receipt, a conflicting retry was rejected, and reopening after input removal returned the original bytes and digest.
## Audit

No findings; checked CUE-004, CUE-005, CUE-006
## Provenance

- evals 2026-12-22T08:12:55.535593Z agent=codex fireweed=0.3.1 playbook=5e05bacdae954379b468564c11429c5532016e26a7afbcd418f9bdb9441e151c tests=25 failing=12 passing=13
- audit 2026-12-22T08:13:27.125104Z agent=codex fireweed=0.3.1 playbook=af82dfbbb21a41a13c693f48de95ff7540e3b1a20f18c8f6a1a65e0106b7dc96 tests=0 failing=0 passing=0
- impl 2026-12-22T08:19:44.46113Z agent=codex fireweed=0.3.1 playbook=5f856d6bcab308b9ff1a8a7c03b9d2547744112aba81dd30dea8f61ec8062b03 tests=39 failing=0 passing=39

