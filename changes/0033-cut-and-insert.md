---
module: cue
---

## Motivation

The page turn must survive moving a knock. A repeated syllable needs a clean join.

## Interface

audio.join(parts, crossfade_ms=...), Audio.insert(at,material,crossfade_ms=...), Audio.replace(start,end,material), Audio.remove(start,end), with frame variants.

Use the retained cue.Run or cue.RunWith boundary. See cue-design.md §§ 4, 6, 8, 11.

## Added

### new:cut-and-insert-splice
Concatenate, trim, repeat and reorder immutable selections, with explicit gaps and per-join fades. Join MUST consume the overlap once with equal-power default. Return a source-to-result map including repeated spans, gaps and overlaps. Plain zero-overlap joins MUST preserve exact frames.

### new:cut-and-insert-insert
An interior insertion MUST add material length minus twice its overlap and preserve samples outside both joins. Replacement and removal MUST close the intended range only. Reject excessive overlaps, negative durations and cuts outside the available source. Warn and suggest nearby quieter boundaries for abrupt nonquiet cuts.

## Modified

## Removed

## Decisions
