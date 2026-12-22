---
module: cue
---

## Motivation

A saved working copy should benefit from a parent render without inheriting decisions from later revisions.

## Interface

cue cache in owner, connected and detached copies. Use cold and warm control runs across processes.

Use the retained cue.Run or cue.RunWith boundary. See cue-design.md §§ 4, 10, 11.

## Added

### new:family-cache-sharing
Connected copies MUST reuse verified identical dry masters across processes, report cache ownership and leave approvals, current selections and proposal state private. A changed scene misses only its affected dependencies. Concurrent publishers MUST never expose partial entries.

### new:family-cache-detached
A missing or invalid share MUST fall back to safe local computation and report scope. A child clear MUST preserve the owner's cache. A detached copy and a full bypass MUST produce identical audio and retain access to local inputs.

## Modified

## Removed

## Decisions
