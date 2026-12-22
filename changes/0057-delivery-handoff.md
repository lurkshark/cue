---
module: cue
---

## Motivation

After Tower was approved, 51 component decisions were still separate. A new director needs playable evidence first.

## Interface

cue next, status, decide delivery:ID TOKEN approve|revise, review delivery:ID and compare --term TEXT --delivery --at ...

Use the retained cue.Run or cue.RunWith boundary. See cue-design.md §§ 6–9.

## Added

### new:delivery-handoff-playback
Cue MUST lead with the current playable delivery, first listen action, pending decisions, open issues, verified fixes and reusable recordings even when script approvals are pending. If edited, report the last playable version as stale with affected chapters and reasons. If damaged, identify the failure and offer an intact alternative or rebuild. No implicit render.

### new:delivery-handoff-acceptance
Cue MUST record a human program decision against exact revision and media identity. A change creates a new unapproved target while preserving the older decision. Neither program acceptance nor verification may change component approvals. Support reopening a prior decision with a reason.

### new:delivery-handoff-clocks
Delivery review MUST page through the complete long master and transitions. Term playback MUST use confirmed output mappings or explicit current chapter offsets. Never silently transfer source ranges through deletions. Preserve listening coverage by exact stage and identity.

## Modified

## Removed

## Decisions
