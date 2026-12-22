---
module: cue
---

## Motivation

Lowering one recurring effect should leave other chapters and most of its own scene reusable.

## Interface

Program check, candidate previews and full renders with changed gain, pan, filters, reflections, envelopes and placements.

Use the retained cue.Run or cue.RunWith boundary. See cue-design.md §§ 4, 10, 11.

## Added

### new:incremental-ranges-ranges
Expose reused and recomputed frame ranges. An isolated level change MUST reuse unaffected dry chapters and unaffected regions in a long changed chapter. Expand invalidation over old and new spans, fades, dependencies and processing tails. Conservatively render a whole affected chapter when timing changes.

### new:incremental-ranges-equivalence
Warm and bypass renders MUST match for cross-boundary excerpts, overlaps, filter history, ducking and delayed returns. Changing a gap shifts chapter positions without invalidating unrelated dry masters. No proposal, private audition or cache hit may mutate an editorial selection.

## Modified

## Removed

## Decisions
