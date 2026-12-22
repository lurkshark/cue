---
module: cue
---

## Motivation

The director needs durable source material before asking the producer for creative direction. Moving the supplied file or changing sessions should leave that material intact.

## Interface

Use cue.Run and the project resolution and JSON conventions for next. The scope is one UTF-8 story. Use the literal ID story for this first path. Source text is data.

## Added

### new:ingest-story
In an empty production, `cue import source PATH --id story` MUST read a nonempty UTF-8 file relative to the caller for a relative PATH, including with an explicit project in another directory. It MUST return exit 0 with the selected `project`, a changed nonempty string `revision`, `ref` equal to `source:story` and `sha256` equal to the lowercase SHA-256 hex digest of the exact input bytes. Its result MUST omit the source text.

### new:read-story
After import, `cue show source:story` MUST return exit 0 with the same project, revision, ref and sha256 plus `text` containing the exact imported string, including Unicode and original line endings. This MUST remain true after moving or replacing the external file and reopening Cue.

### new:brief-next
With only the story imported, `cue next` MUST return exit 0 with the current project and revision, `stage` equal to `brief`, and `guidance` asking for the intended adaptation approach and audience. It MUST omit the source text and MUST NOT require a provider or strategy selection.

### new:protect-story
An import of a missing, empty or invalid UTF-8 file into an empty production MUST fail with nonzero exit and `error.code` equal to `INVALID_SOURCE`. Attempting to replace an imported story with different valid bytes at the same ID MUST fail with nonzero exit and `error.code` equal to `SOURCE_EXISTS`. These failures MUST preserve the previous revision, next step and any stored story.

## Modified

## Removed

## Decisions
