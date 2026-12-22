---
module: cue
---

## Motivation

An offline handoff should preserve the exact multi-scene option a director heard.

## Interface

project.candidate(label=...), candidate.listen(...), candidate.propose(), cue run --propose, cue show, listen and apply. Use distinct windows across multiple scenes.

Use the retained cue.Run or cue.RunWith boundary. See cue-design.md §§ 6–9.

## Added

### new:program-proposals-multi
Freeze complete staged programs, placements, gaps, scene edits, named issue links and input pins. A comparison MUST preserve sibling independence and list changed scenes, impacted decisions and windows in explicit clocks. Include windows covering each cited repair. Reject missing evidence or mismatched issue scope before publishing any option.

### new:program-proposals-handover
Restore exact stereo preview parts after restart without recomputation from mutable files. Apply exactly one complete program atomically through the existing conflict and retry rules. Compare every selected window with its final frames. Verification MUST reject a wrong chapter, unrelated window or stale render.

## Modified

## Removed

## Decisions
