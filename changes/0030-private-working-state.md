---
module: cue
---

## Motivation

A bulk edit must be able to read its staged effects without accidentally committing them.

## Interface

cue run [--apply --key KEY --reason TEXT] FILE|-. Begin with project.brief.update, project.scene(id).line(id).set_text, project.voice(id).direction and project.impact().summary().

Use the retained cue.Run or cue.RunWith boundary. See cue-design.md §§ 4, 6, 8, 11.

## Added

### new:private-working-state-preview
During a run reads MUST see prior staged changes, including affected scenes and derived stale status, while project.base stays immutable. Preview returns an impact summary and discards staged changes. A collection iteration MUST preserve membership at iteration start.

### new:private-working-state-commit
Require a nonblank key and reason for --apply. Direct apply MUST validate and atomically commit all permitted changes with actor, reason, prior and resulting revisions and a receipt. A read-only or no-op execution cannot advance content. A late error, changed base or lost authority MUST leave no partial update and identify the conflict.

### new:private-working-state-retry
A retry using the same key, caller, project, script, imports and arguments MUST return the original successful receipt even after later changes. Reject different inputs under an existing key. A script MUST NOT elevate its mode or make a purchase.

## Modified

## Removed

## Decisions
