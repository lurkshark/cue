---
module: cue
---

## Motivation

In a layered scene the dialogue, effects and ambience are separate recordings. Mixing them used its own JSON draft with its own names. The design has one way to place a sound, so layers become placements with two more abilities: they can loop, and they can drop under speech.

## Interface

- `scene.suggest_mix()` stages a first mix from the scene's cues and selected recordings, and returns what it was unsure of.
- `scene.add_gap(id, at_ms=|after=line, ms=, hold_ms=)` opens a pause in the dialogue. A gap has `set_ms`, `set_hold`, `move` and `remove`.
- `scene.place` also accepts `scene.track(cue)` in place of audio, and `at=gap`. It takes `until=` (a line, a gap or `"end"`), `crossfade_ms=`, `duck_db=` and `normalize_peak=`.
- `cue render scene:ID --stems` keeps `dialogue`, `effects`, `ambience`, `music`, `unscored` and `master`.
- `scene.track(cue)` is the current recording of one sound, with its `edit`.

## Added

### new:was-cue-118
A gap MUST open at a quiet point of the dialogue and move everything later in the scene by its length, once. The dialogue is otherwise unchanged. A gap at a point that isn't quiet is reported with a quieter point nearby.

### new:was-cue-119
`scene.place` MUST also accept `scene.track(cue)`. A placed track plays that cue's selected recording with its current edit, also after either changes, while placed audio never changes. Its position can also be a gap. If the recording is missing, the check fails and names the cue.

### new:was-cue-120
Sounds placed with `at=gap` MUST play one after the other in the order they were placed, each `offset_ms` after the end of the one before. A gap without `ms` lasts until the last one ends plus `hold_ms`, so trimming a sound shortens it. A gap with `ms` has exactly that length, and sounds that don't fit fail. A sound's reflections can run on under the speech.

### new:was-cue-121
With `until`, a sound MUST repeat and end exactly at the start of that line or gap, or at the scene's end, also after the point moves. Too little material for the crossfade, or an end before the start, fails.

### new:was-cue-122
`duck_db` MUST lower only that sound while someone speaks in the scene's dialogue. The placement reports the intervals that it found.

### new:was-cue-123
`cue render scene:ID --stems` MUST keep stems of equal length that add up exactly to `unscored`, and with music to `master`.

### new:was-cue-125
`suggest_mix` MUST stage gaps and placements for every recorded cue, from marks, transcripts and quiet points. What it couldn't settle is returned as uncertain and stays unresolved. It never adds a mark or replaces a mix that exists.

### new:was-cue-127
Changing one gap, offset or level MUST leave every other part of the mix as it was, except that later speech and what is anchored to it move once. A level never moves anything.

### new:track-edits
In a layered scene, `scene.edit` MUST mean the dialogue performance. `scene.track(cue).edit` reads, sets and removes the edit of one sound recording in the same way and leaves the other recordings unchanged.

## Modified

## Removed

## Decisions

- A layer must start between the beginning of the chapter and the end of its dry dialogue, inclusive. It may play past that end.

- A layer inserted in a gap is offset from the gap's start or the preceding layer's direct end. The gap's final hold follows the last direct end.

- Gap cuts strictly increase on the performance's clock and never cut through a confirmed line, even with a fade. An inserted gap or unfaded interior cut must fall where both channels are quiet, about −50 dBFS.

- Detect speech for ducking in the finished dry dialogue, using windows aligned to the start of the chapter. Keep detected speech separate from confirmed line times.

- Suggest a cut for an effect only at a single quiet interval between its neighboring lines, within 750 ms of the preceding line's end. Without a unique cut, stage the effect as unresolved.

## Notes
