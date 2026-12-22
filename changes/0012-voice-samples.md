---
module: cue
---

## Motivation

A listening sample for human comparison must never leak into a generation request.

## Interface

cue reference FILE --voice ID --purpose listening|generation; cue show voice:ID; cue compare VOICE. Explicit generation attachment requires --permit-generation.

Use the retained cue.Run or cue.RunWith boundary. See cue-design.md §§ 5, 7.

## Added

### new:voice-samples-comparison
A voice MUST accept multiple ordered local listening samples without changing generation settings and return labeled playable comparisons with source digests. Include provider voice IDs and character notes only as metadata.

### new:voice-samples-attachment
Setting a generation reference MUST require explicit permission and a decodable nonsilent sample. Store an immutable WAV derived from the whole take with provenance, duration and digest. A rejected replacement preserves the earlier reference. Show exactly which reference is eligible to leave the project.

## Modified

## Removed

## Decisions
