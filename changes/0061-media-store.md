---
module: cue
---

## Motivation

Repeated production copies should share original audio while preserving recovery from a damaged working file.

## Interface

cue storage [--verify], cue storage --export PATH --out NEW_FILE. Use two related copies and a detached copy.

Use the retained cue.Run or cue.RunWith boundary. See cue-design.md §§ 4, 10, 11.

## Added

### new:media-store-objects
Deduplicate matching immutable audio by verified digest across related saves. Report logical bytes, distinct objects, membership and integrity. Modifying a working file MUST NOT change another copy or the recovery source. Detect missing, substituted and corrupted members explicitly.

### new:media-store-recover
Export exactly a listed verified object by its recorded path without overwriting an existing file. Reject traversal, linked paths and corrupt objects. Offline detached copies MUST continue with local media and report when shared recovery is unavailable. Detaching a copy MUST retain local access to cited evidence and proposal playback, subject to the original expiry and integrity checks.

## Modified

## Removed

## Decisions
