---
module: cue
---

## Motivation

Matching transcript spellings hid different vowels. The director needs labeled comparisons of the actual audio.

## Interface

cue compare --term TEXT [--at SCENE:CUE:START_MS:END_MS ...] [--page N|--out FILE]. Optional --delivery after publication.

Use the retained cue.Run or cue.RunWith boundary. See cue-design.md §§ 5, 7.

## Added

### new:term-reels-matches
Find every occurrence from canonical text independently of transcript spelling, returning ordered scene, cue, voice, context, identity, timing source and untimed entries. Manual per-cue ranges MUST override transcript estimates. Reject ambiguous or unrelated manual selections.

### new:term-reels-evidence
A playback request MUST produce a labeled, paged reel or a fresh WAV of available instances, expose skipped instances and guide manual timing for the rest. With no playable matches return the list and recovery instructions. Neither playback nor matching text marks a reading correct.

## Modified

## Removed

## Decisions
