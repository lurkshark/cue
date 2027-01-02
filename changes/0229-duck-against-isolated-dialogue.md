---
bases:
    CUE-504: ee1ffe0d
module: cue
---

## Motivation

Background sound in a performance can trigger speech detection for an entire chapter. A composer needs to know when to use manual levels instead.

## Interface

Base automatic ducking on the selected performance's recorded contents. Keep manual gain and fades available. For program placements include each scene audible in the affected interval, including both sides of a crossfade.

## Added

### new:program-speech-source
An automatically ducked program placement MUST use isolated speech on the assembled clock with gaps, overlaps and tails. Name any overlapping scene with a mixed or unknown base and refuse unsafe ducking. A mixed scene outside the affected region has no effect.

### new:recheck-ducking
If a previously duckable interval now includes a mixed or unknown take, checks and render MUST identify the placement and scene as unresolved until corrected. Clearing ducking or restoring suitable audio resolves that reason. Do not silently change the amount.

## Modified

### CUE-504
`duck_db` MUST lower only the placed sound during detected dialogue on an isolated base and report the intervals. Reject nonzero ducking on mixed or unknown performance contents with the placement ID and a manual level or fade alternative. Zero turns ducking off.

## Removed

## Decisions

## Notes

Update existing dry-dialogue fixtures to declare isolation when importing. Include overlapping scenes, placement moves, old mixed recordings after a configuration switch and an unchanged dry recording after switching providers.
