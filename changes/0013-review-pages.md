---
module: cue
---

## Motivation

A complete pass through a long recording should survive restarts, overlaps and interrupted retrieval.

## Interface

cue review REF [--page N]; cue review REF --heard START_MS END_MS --sha HASH --note TEXT; cue history REF. Begin with raw takes.

Use the retained cue.Run or cue.RunWith boundary. See cue-design.md §§ 5, 7.

## Added

### new:review-pages-pages
Review MUST offer overlapping ordered pages covering every frame including the last, with label, stage, source hash, coordinates, scene cue context and a continuation through the listening bridge. Reopening with identical audio and settings reuses verified preparation. Detect a corrupt cached page and recover from the original.

### new:review-pages-reported
Only an explicit valid heard report MUST add an observation with exact audio identity, interval, actor and note. Reject stale identity, blank evidence and invalid spans. history MUST recover reports separately from content edits. Fetching a page or recording a note cannot approve a take.

### new:review-pages-resume
status MUST show union coverage, never double-count overlaps and distinguish unknown, partial and complete. next MUST target the earliest uncovered interval when review is next. Coverage cannot transfer between different recordings or raw and edited stages.

## Modified

## Removed

## Decisions
