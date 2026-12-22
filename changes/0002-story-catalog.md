---
module: cue
---

## Motivation

An agent adapting several passages needs stable source citations even after files move.

## Interface

cue import source PATH --id ID, cue show source:ID, cue status. IDs start with an ASCII letter or digit followed by letters, digits, underscores or hyphens.

Use the retained cue.Run or cue.RunWith boundary. See cue-design.md §§ 3, 5, 10.

## Added

### new:story-catalog-story
Import MUST store exact nonempty UTF-8 bytes from a caller-relative or absolute file, return source ref, digest and new revision, and show MUST return that text and digest after removal of the input. Preserve Unicode and line endings. Never execute source text.

### new:story-catalog-catalog
status MUST list source summaries in import order without bodies. A byte-identical repeated import to the same ID reuses its ref and revision. Reject changed bytes at that ID, invalid IDs, missing files and invalid UTF-8 with distinct actionable diagnostics and no partial write.

### new:story-catalog-intake
next with a source and no answers MUST lead with the first creative question, naming the source, and explain how to supply adaptation intent before choosing any model. The same project scope rules as next apply to every project command.

## Modified

## Removed

## Decisions
