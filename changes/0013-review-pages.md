---
module: cue
---

## Motivation

A complete pass through a long recording should survive restarts, overlaps and interrupted retrieval.

## Interface

cue review REF [--page N]; cue review REF --heard START_MS END_MS --sha HASH --note TEXT; cue history REF. Begin with raw takes.

Start review with no logged issues. Compare the first page under delegated, consultative and autonomous policies. Keep the instructions compact and usable before later issue commands exist.

Use the retained cue.Run or cue.RunWith boundary. See cue-design.md §§ 5, 7.

## Added

### new:review-pages-pages
Review MUST offer overlapping ordered pages covering every frame including the last, with label, stage, source hash, coordinates, scene cue context and a continuation through the listening bridge. Reopening with identical audio and settings reuses verified preparation. Detect a corrupt cached page and recover from the original.

### new:review-pages-reported
Only an explicit valid heard report MUST add an observation with exact audio identity, interval, actor and note. Reject stale identity, blank evidence and invalid spans. history MUST recover reports separately from content edits. Fetching a page or recording a note cannot approve a take.

### new:review-pages-resume
status MUST show union coverage, never double-count overlaps and distinguish unknown, partial and complete. next MUST target the earliest uncovered interval when review is next. Coverage cannot transfer between different recordings or raw and edited stages.

### new:review-pages-first-listen
Before a defect is filed, the first review page MUST identify who may act under the current policy. Ask for scene, time, evidence, expectation and observation. Prompt the agent to compare editing, regeneration with revised direction and appropriate acceptance, weigh quality, cost, continuity and performance risk, then record a choice before acting. Playback alone grants no approval.

## Modified

## Removed

## Decisions
