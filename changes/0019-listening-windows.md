---
module: cue
---

## Motivation

A fresh director needs both full coverage and efficient searches for stray endings or effects.

## Interface

cue windows FILE|REF [--endings|--events|--tones|--attacks|--sound SAMPLE]; cue listen --batch -.

Use the retained cue.Run or cue.RunWith boundary. See cue-design.md §§ 5, 7.

## Added

### new:listening-windows-windows
Return a valid batch plan covering long recordings with overlap and no uncovered tail. Focus modes MUST instead return labeled candidate ranges with surrounding audio, absolute offsets and counts. Endings include the final speech island. Silence has no invented events.

### new:listening-windows-locate
A supplied sample MUST find repeated occurrences even with different levels, report ranked scores, suppress duplicate nearby peaks and identify weak results as uncertain. Reject silent samples. Do not turn a similarity match into a placement or decision.

## Modified

## Removed

## Decisions
