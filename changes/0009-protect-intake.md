---
module: cue
---

## Motivation

Opening an inner production with a redirected or broken .cue directory can silently write a story to another production. The director needs an actionable failure at the damaged boundary.

## Interface

Use cue.Run with the project discovery rules of CUE-003 and CUE-004. Keep support for reaching a real production through a link to its root.

## Added

### new:linked-metadata
When discovery or an explicit root encounters a symbolic link at .cue, including a dangling link, project commands MUST fail with nonzero exit and error.code INVALID_PROJECT. Preserve the link, linked production and enclosing production. An explicit root pointing to a valid production through a symlink to its root MUST still work.

### new:inconsistent-state
A marker containing an impossible intake sequence (brief without story, scene without a complete brief or take without scene), an invalid take digest or inconsistent listening evidence (wrong take, blank text or range outside the take) MUST fail with nonzero exit and error.code INVALID_PROJECT on next and writes. Preserve the marker and never fall through to another project.

## Modified

## Removed

## Decisions
