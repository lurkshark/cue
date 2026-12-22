---
module: cue
---

## Motivation

A later dialogue cut moved an effect that should follow a spoken line. A fixed clock cue should stay put.

## Interface

cue mark TAKE CUE START_MS END_MS --sha HASH; scene.place after a line or at a named source marker, offset_ms optional. Use cue impact or project.impact().

Use the retained cue.Run or cue.RunWith boundary. See cue-design.md §§ 6–9.

## Added

### new:verified-anchors-coordinates
Persist manual confirmed line spans and named point markers in the original clock. Resolve an after-line placement from the confirmed end plus offset. Source-anchored placements MUST follow retained material through edits. Timeline placements MUST remain fixed. Report the resolved output clock for each.

### new:verified-anchors-ambiguity
Reject conflicting anchors. Estimates alone never establish confirmation. Missing, partially cut, removed or duplicated anchors and changed takes MUST flag the affected placement, block final rendering and preserve the last good result until explicitly remapped.

## Modified

## Removed

## Decisions
