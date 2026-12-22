---
module: cue
---

## Motivation

The same agent who listens in code needs compact access to decisions and observations.

## Interface

project.status(), project.history(), project.issues(), project.proposals(), project.impact(), project.issue(...), issue.resolve(...), issue.verify(...), review.term_matches(...), review.probe(...), review.windows(...), review.analyze(...).

Use the retained cue.Run or cue.RunWith boundary. See cue-design.md §§ 4, 6, 8, 11.

## Added

### new:host-editorial-views
Expose the same ordered statuses, coverage, review tokens, impacts, pending approvals, comparison and verification evidence as the commands, filterable by scene and target. Querying MUST never mutate state. Probing, analysis, windows and term matches MUST work on staged media with their actual time coordinates.

### new:host-editorial-decisions
Permit recording an issue, an authorized agent remedy and verification via staged calls with the same validation as commands. No script may impersonate a producer, self-approve, relax policy or authorize a purchase. A failure anywhere in a multi-issue batch MUST leave all issue versions intact. A combined repair MUST validate all affected issues including staged ones, even if a script omits their links. A failed batch cannot commit audio.

## Modified

## Removed

## Decisions
