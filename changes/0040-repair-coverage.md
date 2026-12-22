---
module: cue
---

## Motivation

After a cut, directors need to resume listening to the repair without losing the original pass or confusing timeline positions.

## Interface

cue review edit:ID --page N and --heard, cue status SCENE, cue next, cue show edit:ID. Use a move, a repeated span and an overlapping fade.

Use the retained cue.Run or cue.RunWith boundary. See cue-design.md §§ 4, 6, 8, 11.

## Added

### new:repair-coverage-clocks
Expose independent raw and edited progress, map result frames to source spans including both sides of a crossfade, and mark generated silence. The active repair MUST lead to affected output windows on resume. Raw observations remain available without granting edited coverage.

### new:repair-coverage-recheck
Bind a heard interval to the exact edited audio identity. If the edit changes, earlier progress MUST remain attributable without covering different output. Restore the earliest outstanding check and identify the verified edit after a later pass. Reject raw clock offsets offered for edited evidence.

## Modified

## Removed

## Decisions
