---
module: cue
---

## Motivation

A producer wants to know what a revision will cost before authorizing it.

## Interface

cue impact line SCENE CUE TEXT, impact voice ID DIRECTION, impact bible TEXT, impact strategy ID. Return the identical dependency view from staged scripts when available.

Run the ordinary cue terms preview for setting and removing a reading shared across scenes. Compare impact with the actual changes in a separate copy. An imported recording without a provider receipt remains unassessed.

Use the retained cue.Run or cue.RunWith boundary. See cue-design.md §§ 7–10.

## Added

### new:impact-preview-delta
Preview MUST identify changed fields, affected scenes, stale or reusable recordings, decisions that lose coverage and listening still needed. An unchanged input MUST produce an empty impact. Preserve the original revision, selected media, decisions and budget.

### new:impact-preview-scope
A shared voice change MUST include every speaking scene and exclude others. A bible-only guidance edit MUST flag review independently of request changes. Imported audio with no provider inputs MUST report unassessed request identity. Invalid targets fail before staging.

### new:impact-preview-pronunciation
Glossary previews MUST include affected decisions, retained approvals, recording dependencies and listening work in addition to text changes. Report only affected scenes, distinguish unchanged recordings from unknown reuse, and leave project state untouched. Use the same dependency rules as other impact previews.

## Modified

## Removed

## Decisions
