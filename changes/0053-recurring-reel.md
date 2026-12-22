---
module: cue
---

## Motivation

An editor must recognize a signal across dialogue, untreated samples and different rooms.

## Interface

cue reel FILE SAMPLE [--program MANIFEST] [--match-level] [--out DIR] or cue reel FILE --at MS ... --duration-ms N. Host review.reel and review.compare.

Use the retained cue.Run or cue.RunWith boundary. See cue-design.md §§ 6–9.

## Added

### new:recurring-reel-recurrences
A matching assembly manifest MUST locate exact occurrences by dry asset identity, with scene and program offsets, applied treatment and requested context. Verify the master digest and chapter bounds. On raw media offer similarity matches explicitly marked approximate. Reject inconsistent supplied manifests.

### new:recurring-reel-compare
Manual positions and labeled audio selections MUST produce the same indexed stereo comparison path. Optional level matching reports gains, preserves relative channels and prevents overload. Hosted before/after comparisons align by placement identity in both manifests or ask for ranges when unresolved. Export only to new destinations.

## Modified

## Removed

## Decisions
