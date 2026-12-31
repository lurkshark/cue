---
module: cue
---

## Motivation

The same sound belongs in many scenes, at positions that have to follow the words around them. Agents have had to copy digests into pins so that Cue could notice when a performance changed. Cue can remember that itself.

## Interface

- `scene.place(audio, id=, ...)` returns a placement. Its position is one of `at_ms=`, `after=line`, `before=line` or `at=marker`, with an optional signed `offset_ms=`. It also takes `gain_db=`, `pan=`, `fade_in_ms=`, `fade_out_ms=` and `replace_ms=`.
- A placement has `set_gain`, `adjust_gain`, `set_position`, `set_audio`, `confirm_timing` and `remove`. `scene.placement(id)` returns one and `scene.placements` lists them. `scene.placements(sound_id)` filters.
- `scene.add_envelope(id=, start_ms=, end_ms=, gain_db=, fade_ms=)`, `scene.envelope(id)` and `scene.envelopes`. An envelope has `set`, `confirm_timing` and `remove`.
- `scene.mix.render()` returns the scene with everything placed.

## Added

### new:was-cue-112
One sound MUST be placeable any number of times, each with its own position, level, pan and treatment. The scene grows to include the last tail. A placement reports its resolved start, end and sound.

### new:was-cue-113
`adjust_gain` MUST add decibels and `set_gain` replace them. Changing, replacing or removing one placement leaves the others alone. A repeated ID or an invalid setting fails and names the placement.

### new:was-cue-115
A placement MUST follow its anchor through edits of the scene. `after=line` starts the sound `offset_ms` after the line ends, `before=line` starts it `offset_ms` from the line's start, and `at=marker` starts it `offset_ms` from the marker. A position from `at_ms` stays where it is. If the anchor has no confirmed position, or was cut or duplicated, the placement is unresolved.

### new:was-cue-116
An envelope MUST change the scene's own sound inside its interval and leave placed sounds alone. It has an ID and can be listed, changed, moved, confirmed and removed like a placement. A repeated ID or an interval that overlaps another envelope fails.

### new:was-cue-117
When the performance under a placement or an envelope with a fixed time changes, the timing MUST be flagged in the impact until the agent calls `confirm_timing` or moves it. Adding a sound or an envelope doesn't flag others.

### new:was-cue-131
A scene with an unresolved or flagged placement or envelope MUST fail `cue check` and `cue render` with its ID and reason. It can still be saved, played with its last good timing, and worked on.

### new:mix-overload
A mix that exceeds full scale MUST be reported by `cue check` and refused by `cue render` with `MIX_OVERLOAD`, the position, and the reduction that would fit. It can be saved, since saving measures nothing.

### new:compare-around
`review.compare(before, after, around=ID)` MUST find that placement in both renders and play it with the sound around it. If it isn't in both, the call fails and asks for `start_ms` and `end_ms`.

### new:mix-coverage
Listening coverage of a scene's mix MUST carry over to a later version exactly where the audio is unchanged, including where it moved. A changed level, sound or gap needs another listen only where it can be heard. A report on a preview doesn't count for the applied scene.

## Modified

## Removed

## Decisions

- Check a scene mix for overload after summing the performance and all placements.

- Any net change to a placement's settings requires a new review of the mix, even if the resulting audio is identical. A scene approval covers the exact committed mix.

- Apply a placement's offset after mapping its verified source position onto the output clock.

- A placement keeps the confirmed range and exact take it was anchored to. Confirming new timing for that line or marker never moves existing placements silently.

- A placement offset can be negative if the resolved sound still fits within the scene timeline.

- A placement that replaces dialogue silences it from the placement's resolved start, for a span that fits within both the trimmed direct sound and the remaining dry scene. Warn that dialogue underneath can be affected.

## Notes

From #72: a timed edit remembers the digest of the performance it was made against. For an integrated scene that is the selected take and its edit. For a layered scene it is the dialogue. No script or output shows that digest as something to copy.
