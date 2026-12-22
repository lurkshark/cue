---
module: cue
---

## Motivation

A transition and its music belong to the program rather than to a voice performance.

## Interface

project.program.edit(), project.program.set_edit(edit) and program.render(). Edit includes order, gap_ms, scene overrides, transition overlaps and program placements.

Remove a middle chapter with an existing transition and a sound anchored to it. Require an explicit repair of the invalid anchor. Restore the chapter and check that an unrelated chapter still uses the same recording.

Use the retained cue.Run or cue.RunWith boundary. See cue-design.md §§ 6–9.

## Added

### new:assembly-direction-assembly
Expose an independent editable value of the active program. Reorder chapters once each, override gaps, apply bounded stereo overlaps and place a sound at an absolute program time or relative to a chapter. Preserve chapter-local placements. A gap and overlap at one join MUST conflict. Include overlap and tail extents in the manifest.

### new:assembly-direction-revisions
Require dry pins for timed overrides. Include each active scene exactly once. Reject retired, duplicate or omitted chapters, stale bindings and impossible transitions. Flag overrides orphaned by retirement and offer remapping. Committed changes MUST invalidate only dependent assembly reviews. Unrelated recording and scene selections MUST survive. Resolve program anchors after gap changes. Direct assembly changes MUST check all affected repairs, including timing moves across chapters, before committing.

## Modified

## Removed

## Decisions
