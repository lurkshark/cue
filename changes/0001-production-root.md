---
module: cue
---

## Motivation

A director must find the intended drama even in the middle of intake.

## Interface

cue init PATH, cue [--project DIR] next. Invoke through Run with independent calls and temporary working directories.

Use the retained cue.Run or cue.RunWith boundary. See cue-design.md §§ 3, 5, 10.

## Added

### new:production-root-identity
init MUST create the named root and a versioned .cue/project.json marker, return distinct stable project and revision strings, then next MUST return those identities, stage source and guidance to import a story on every reopen. Refuse to overwrite an existing project or nonempty unrelated folder with PROJECT_EXISTS.

### new:production-root-scope
next MUST find the closest marker from the physical caller directory upward, even during intake. An explicit project overrides discovery and names only that exact root. Missing markers return NO_PROJECT and an override example without creating anything.

### new:production-root-boundary
A corrupt, unreadable or symlinked marker or linked .cue directory MUST return INVALID_PROJECT without falling through or changing either project. Resolving a symlink to a valid project root itself is allowed.

## Modified

## Removed

## Decisions
