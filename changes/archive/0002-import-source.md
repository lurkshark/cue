---
module: cue
phase: applied
run: 20261222T032632-bc376ce3f114d71d28865ff6
---

## Motivation

The director needs durable source material before asking the producer for creative direction. Moving the supplied file or changing sessions should leave that material intact.

## Interface

Use cue.Run and the project resolution and JSON conventions for next. The scope is one UTF-8 story. Use the literal ID story for this first path. Source text is data.

## Added

### CUE-005
In an empty production, `cue import source PATH --id story` MUST read a nonempty UTF-8 file relative to the caller for a relative PATH, including with an explicit project in another directory. It MUST return exit 0 with the selected `project`, a changed nonempty string `revision`, `ref` equal to `source:story` and `sha256` equal to the lowercase SHA-256 hex digest of the exact input bytes. Its result MUST omit the source text.

### CUE-006
After import, `cue show source:story` MUST return exit 0 with the same project, revision, ref and sha256 plus `text` containing the exact imported string, including Unicode and original line endings. This MUST remain true after moving or replacing the external file and reopening Cue.

### CUE-007
With only the story imported, `cue next` MUST return exit 0 with the current project and revision, `stage` equal to `brief`, and `guidance` asking for the intended adaptation approach and audience. It MUST omit the source text and MUST NOT require a provider or strategy selection.

### CUE-008
An import of a missing, empty or invalid UTF-8 file into an empty production MUST fail with nonzero exit and `error.code` equal to `INVALID_SOURCE`. Attempting to replace an imported story with different valid bytes at the same ID MUST fail with nonzero exit and `error.code` equal to `SOURCE_EXISTS`. These failures MUST preserve the previous revision, next step and any stored story.

## Modified

## Removed

## Decisions

Retrying an import of the same bytes at the same ID returns the existing receipt without advancing the revision.

## Provenance

- evals 2026-12-22T03:27:06.639965Z agent=manual fireweed=0.3.1 playbook=5e05bacdae954379b468564c11429c5532016e26a7afbcd418f9bdb9441e151c tests=8 failing=4 passing=4
- audit 2026-12-22T03:27:12.777959Z agent=manual fireweed=0.3.1 playbook=af82dfbbb21a41a13c693f48de95ff7540e3b1a20f18c8f6a1a65e0106b7dc96 tests=0 failing=0 passing=0
- impl 2026-12-22T03:27:48.782316Z agent=manual fireweed=0.3.1 playbook=5f856d6bcab308b9ff1a8a7c03b9d2547744112aba81dd30dea8f61ec8062b03 tests=8 failing=0 passing=8

## Audit

No findings; checked CUE-005, CUE-006, CUE-007, CUE-008
