---
module: cue
---

## Motivation

The wine pour in The Double Shadow matched the nominal time but missed the spoken offer by about 23 seconds.

## Interface

cue review SCENE --timing [SOUND_ID LINE_ID] [--sound-ms N] [--line-ms N].

Use the retained cue.Run or cue.RunWith boundary. See cue-design.md §§ 5, 7.

## Added

### new:timing-check-timing
Cue MUST list sound IDs, planned starts and surrounding dialogue IDs. For a selected pair return planned and measured or estimated positions on the raw clock and signed line_minus_sound_ms. Positive means sound first. Mark unavailable data explicitly.

### new:timing-check-paired
Manual offsets MUST override the respective estimate independently. Return a batch-playable plan covering both events even when far apart, with labels and line text. Reject wrong cue kinds and out-of-range times. Preserve all editorial state.

## Modified

## Removed

## Decisions
