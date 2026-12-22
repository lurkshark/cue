---
module: cue
---

## Motivation

The Wonderful Window placed separate effects into measured gaps while preserving the dialogue.

## Interface

cue mix-check SCENE DRAFT; cue render SCENE DRAFT. For layered scenes accept a versioned edit with dialogue_sha256, named gaps, layers keyed by sound cue and tail_ms.

For an insert, supply an ordered effects list and optional nonnegative hold_ms. Start with 100 ms of dialogue, a sample at 80 ms and a quiet cut at 50 ms. Add 10 ms of lead-in, a 4 ms offset, a 30 ms ring and a 5 ms hold. Expect the ring at 64–94 ms, the sample at 129 ms and duration 149 ms. Repeat with two effects, changed trims, no hold and a delayed reflection.

Use the retained cue.Run or cue.RunWith boundary. See cue-design.md §§ 6–9.

## Added

### new:layered-dialogue-gaps
Cue MUST construct a stereo dialogue timeline from the selected performance. Support ordered named gaps at valid original offsets with boundary fades and optional leading silence. Preserve explicit fixed pauses. Rebase later positions exactly once. Return the named gaps, source map, speech spans and chapter-local clock.

### new:layered-dialogue-layers
Cue MUST resolve isolated selected effects, ambience and imported music by cue and digest. Place each relative to start, a named gap, speech end or finish plus signed offset. Apply trim, requested peak normalization, fades, gain, pan and treatment once. Reject missing or stale layers, conflicting anchors, unsafe cuts and out-of-bounds starts with the responsible ID.

### new:layered-dialogue-inserts
An effect insert MUST advance the next line by each ordered offset and trimmed direct duration plus the final hold, which defaults to zero. Recalculate from source frames after every trim. Place subsequent effects relative to the preceding direct end. Reflections may overlap later speech and extend the render without delaying dialogue. Reject invalid or repeated effect IDs, negative insert offsets and nonquiet cuts.

## Modified

## Removed

## Decisions
