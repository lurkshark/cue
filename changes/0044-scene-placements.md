---
module: cue
---

## Motivation

A recurring signal needs a shared dry asset with independent decisions per occurrence.

## Interface

scene.place(audio,id=...,at_ms=...,anchor="timeline",...), scene.placement(id), scene.placements(sound_id), scene.mix.render(). Expose placement metadata through show scene:ID.

Use the retained cue.Run or cue.RunWith boundary. See cue-design.md §§ 6–9.

## Added

### new:scene-placements-layout
Place one sound repeatedly, sum overlaps at exact scene frames, support trim, fades, gain, pan and acoustic settings independently per occurrence and extend duration through the final decay. Host inspection MUST expose resolved spans, location, gains and dry identity.

### new:scene-placements-adjust
adjust_gain adds dB, set_gain replaces it. Replace or remove one placement without altering siblings. Apply MUST change only relevant mix and review identities. Reject duplicate placement IDs, invalid settings and overload at final encoding. Keep earlier playable results. When a placement replaces or masks disputed audio, require the same affected-issue check on commit.

## Modified

## Removed

## Decisions
