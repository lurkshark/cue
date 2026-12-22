---
module: cue
---

## Motivation

A director should be able to stage the poker, glass and china without an old edit sheet.

## Interface

cue suggest SCENE [TEMPLATE]; cue audition SCENE DRAFT [CUE] [--at-ms N] [--gain-db N] [--offset-ms N] [--hold-ms N].

Use the retained cue.Run or cue.RunWith boundary. See cue-design.md §§ 6–9.

## Added

### new:gap-suggestions-suggest
Cue MUST produce a new editable draft from ordered cues, selected recordings and optional bound transcript. Associate effects with preceding dialogue, narrow candidate quiet boundaries using line context, then check local audio. Resolve multiple lines in one segment or mark uncertain. Include room start and explicit score instruction. Work without a previous edit.

### new:gap-suggestions-fallback
Without timing evidence Cue MUST report candidate silences and ambiguous associations honestly. Honor supplied manual timing overrides, reject stale templates, preserve the previous draft and avoid committing suggestions as verified anchors.

### new:gap-suggestions-refine
Audition MUST isolate a requested cue in context or return ordered windows for all cues. Each refinement creates a separate draft. Change only the requested input when refining a boundary, hold, offset or level. Preview frames MUST match the corresponding full draft render. Resizing an inserted effect or offset MUST recompute the gap and move downstream speech once. Preserve independent fixed pauses. Level changes cannot shift speech.

## Modified

## Removed

## Decisions
