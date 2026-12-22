---
module: cue
---

## Motivation

An offline handoff should preserve the exact multi-scene option a director heard.

## Interface

project.candidate(label=...), candidate.listen(...), candidate.propose(), cue run --propose, cue show, listen and apply. Use distinct windows across multiple scenes.

Use two scenes with independent defects. Try direct application and nomination with one link missing. Try stale evidence and a policy change before applying a saved choice. With valid choices, move both windows, commit, restart and verify just one repair. Check that the other remains pending with its own playable range. Allow an unrelated edit.

Use the retained cue.Run or cue.RunWith boundary. See cue-design.md §§ 6–9.

## Added

### new:program-proposals-multi
Freeze complete staged programs, placements, gaps, scene edits, named issue links and input pins. A comparison MUST preserve sibling independence and list changed scenes, impacted decisions and windows in explicit clocks. Require a current link and covering window for every affected repair. Reject omitted links, missing evidence or mismatched issue scope before saving any option.

### new:program-proposals-handover
Restore exact stereo preview parts after restart without recomputation from mutable files. Apply exactly one complete program atomically through the existing conflict and retry rules. Compare every selected window with its final frames. Verification MUST reject a wrong chapter, unrelated window or stale render. Map each pending check to its own resulting range and issue version. Verifying one MUST leave the others pending across restarts.

## Modified

## Removed

## Decisions
