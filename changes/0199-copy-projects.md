---
module: cue
---

## Motivation

Trying a different direction for a whole production means working in a copy. The old copies shared a recovery store and a cache with their parent, which took more code and more rules than the copies were worth.

## Interface

`cue init PATH --from PROJECT` creates an independent copy of a committed project.

## Added

### new:was-cue-148
A copy MUST be a project of its own, with its own identity and every file it needs, that keeps working after the original is moved or deleted. Nothing done in one affects the other.

### new:was-cue-150
A copy MUST keep the script, recordings with their receipts, edits, decisions, heard reports, issues with their audio, recipes and renders. If a file that these need is missing or damaged, the copy fails and names what uses it.

### new:was-cue-149
A copy MUST NOT carry over the budget, grants, open orders, holds, charges or unapplied changes. If the original has unsettled parts, the result lists them as staying there. An existing path fails, and no partial copy is left.

## Modified

## Removed

## Decisions

## Notes
