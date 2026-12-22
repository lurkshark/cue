---
module: cue
---

## Motivation

A shared filter should act once on every dry bell and never confer editing permission.

## Interface

Hosted load, cue api treatments, cue run @builtin/review-joins --arg scene=ID. Use the same limits for files, stdin and named recipes.

Use the retained cue.Run or cue.RunWith boundary. See cue-design.md §§ 4, 10, 11.

## Added

### new:safe-treatments-library
Provide pure setting factories with explicit imports. Load from project libraries only within their namespace. Reject cycles, traversal, symlink escapes, unknown versions, host effects at module load and dependencies beyond 16 libraries or 256 KiB. Calling the same factory twice MUST leave the original settings independent.

### new:safe-treatments-capability
Intersect declared, caller and mode capabilities for project.read, audio.render and project.edit. An import cannot widen privileges. A pinned review-joins built-in MUST list and audition actual join contexts without applying changes. Project recipes cannot shadow built-ins.

## Modified

## Removed

## Decisions
