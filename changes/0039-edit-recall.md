---
module: cue
---

## Motivation

Conflicting feedback may call for an earlier edit or an uncut comparison several sessions later.

## Interface

cue takes SCENE --keep NAME edited --reason TEXT; cue show edit:ID; cue listen edit:ID; scene.edit_at(ID).

Use the retained cue.Run or cue.RunWith boundary. See cue-design.md §§ 4, 6, 8, 11.

## Added

### new:edit-recall-recall
Keep and replay MUST bind the exact active cuts and rendered digest independently of later edits. A named comparison MUST allow original, replacement and repaired windows in one labeled reel. Reject corrupt or unrepeatable saved edits.

### new:edit-recall-history
Cue MUST list prior edit IDs, reasons, parents and current flag. Resolve an old direct edit as well as a proposal without recreating it in new code. Allow staging a prior version as a new edit with normal validation. Preserve newer history and never relabel the old commit as current.

## Modified

## Removed

## Decisions
