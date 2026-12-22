---
module: cue
---

## Motivation

An editor must recognize a signal across dialogue, untreated samples and different rooms.

## Interface

cue reel FILE SAMPLE [--program MANIFEST] [--match-level] [--out DIR] or cue reel FILE --at MS ... --duration-ms N. Host review.reel and review.compare.

Extract a signal already embedded in one take, then place it twice with different room treatments. Check that one requested comparison yields exactly three occurrences with context, one approximate and two known. Include a similarity hit overlapping a reflection tail.

Use the retained cue.Run or cue.RunWith boundary. See cue-design.md §§ 6–9.

## Added

### new:recurring-reel-recurrences
A matching assembly manifest MUST locate exact occurrences by dry asset identity, with scene and program offsets, applied treatment and requested context. Verify the master digest and chapter bounds. On raw media offer similarity matches explicitly marked approximate. Reject inconsistent supplied manifests.

### new:recurring-reel-compare
Manual positions and labeled audio selections MUST produce the same indexed stereo comparison path. Optional level matching reports gains, preserves relative channels and prevents overload. Hosted before/after comparisons align by placement identity in both manifests or ask for ranges when unresolved. Export only to new destinations.

### new:recurring-reel-combined
For a searchable sample and verified manifest, one reel MUST merge exact placements with approximate waveform matches elsewhere in the program in chronological order. Prefer known placements and suppress approximate hits overlapping their direct spans or tails. Label provenance, times and uncertain matches. If similarity search is unavailable, retain verified placements with a diagnostic. Use the same behavior from hosted code.

## Modified

## Removed

## Decisions
