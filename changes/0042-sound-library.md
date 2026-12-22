---
module: cue
---

## Motivation

A discarded garden take supplied the missing sword sound in a later scene.

## Interface

cue sound ID FILE_OR_REF [START_MS END_MS], cue sounds, cue show sound:ID, project.sound(id).audio and project.add_sound(id,audio).

Use the retained cue.Run or cue.RunWith boundary. See cue-design.md §§ 6–9.

## Added

### new:sound-library-asset
Import MUST capture an immutable whole recording or exact selected excerpt as a reusable stereo asset with source hash, span, sample count, ID and output digest. Allow extraction from a superseded recording. Validate duration and non-silence. Never alter the original.

### new:sound-library-library
List, listen, inspect and export by stable ID across sessions. Hosted creation MUST obey preview and atomic apply. Reject colliding IDs, invalid ranges or damaged media. A later source edit MUST leave a stored extraction playable.

## Modified

## Removed

## Decisions
