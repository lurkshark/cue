---
module: cue
---

## Motivation

After contradictory direction, restore one earlier kitchen treatment while retaining the newer causeway.

## Interface

project.program.history(), project.program.at(ID[, scene]), cue history program. Direct and proposed commits share history.

Use the retained cue.Run or cue.RunWith boundary. See cue-design.md §§ 6–9.

## Added

### new:assembly-history-versions
Cue MUST return stable IDs, actor, decision reason, active flag, parent and changed scenes in chronology. Retrieve a complete stored assembly or one chapter's overrides including explicit gaps as an independent value. Original program audio and selected previews remain addressable.

### new:assembly-history-cherry-pick
A new candidate MUST allow recalling one chapter into the current edit while keeping other chapters, order, sounds and decisions. Revalidate dependencies and reject stale pins. The resulting commit MUST have the previous current edit as parent. Missing history MUST give an actionable error.

## Modified

## Removed

## Decisions
