---
module: cue
---

## Motivation

The Wonderful Window placed separate effects into measured gaps while preserving the dialogue.

## Interface

cue mix-check SCENE DRAFT; cue render SCENE DRAFT. For layered scenes accept a versioned edit with dialogue_sha256, named gaps, layers keyed by sound cue and tail_ms.

Use the retained cue.Run or cue.RunWith boundary. See cue-design.md §§ 6–9.

## Added

### new:layered-dialogue-gaps
Cue MUST construct a stereo dialogue timeline from the selected performance. Apply ordered named gaps with positive holds at valid original offsets and boundary fades. Rebase later positions exactly once. Return the named gaps, source map, speech spans and chapter-local clock.

### new:layered-dialogue-layers
Cue MUST resolve isolated selected effects, ambience and imported music by cue and digest. Place each relative to start, a named gap, speech end or finish plus signed offset. Apply trim, requested peak normalization, fades, gain, pan and treatment once. Reject missing or stale layers, conflicting anchors, unsafe cuts and out-of-bounds starts with the responsible ID.

## Modified

## Removed

## Decisions
