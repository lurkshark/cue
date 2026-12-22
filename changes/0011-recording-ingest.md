---
module: cue
---

## Motivation

Offline directors must work with real recordings without pretending a purchase took place.

## Interface

cue import take FILE --scene ID --job JOB --id TAKE; cue show take:TAKE; cue check SCENE. Use performance for dialogue, a sound cue ID for an isolated layer.

Use the retained cue.Run or cue.RunWith boundary. See cue-design.md §§ 5, 7.

## Added

### new:recording-ingest-ingest
Ingest MUST preserve original bytes and format by digest, return stable take identity, scene, job, source provenance and technical measurements, and keep playback possible after removal of the incoming file. Imported media MUST remain distinguishable from provider output and carry no invented request or cost.

### new:recording-ingest-select
The first valid recording of a job MUST become its raw selection. A second ID MUST preserve the first and remain available without silently replacing it. Prevent ID collisions, missing scenes, mismatched jobs, drafts, silence and invalid audio from partially changing the catalog.

### new:recording-ingest-integrity
check MUST distinguish missing selection, failed digest, failed decode and usable imported recording for each required job, exit nonzero on missing or damaged inputs and leave all originals intact. For absent audio, next offers the appropriate import command. Never silently substitute a different take.

## Modified

## Removed

## Decisions
