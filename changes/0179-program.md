---
module: cue
---

## Motivation

A program is the active scenes in order, with gaps, overlaps and sounds that belong to no single scene. Plans, edit dictionaries and pins become methods with the same names as on a scene. It has to be possible to set up a program before every scene is recorded. A recurring sound also has to be compared across every place it occurs, including copies that a model baked into a performance.

## Interface

- `program = project.program`, with `set_order(ids)`, `set_gap(before=, ms=)`, `set_default_gap(ms)`, `overlap(first, second, ms=)` and `clear_join(first, second)`.
- `program.place(...)` takes the arguments of `scene.place`. `after=` and `before=` accept a scene.
- `program.placement(id)`, `program.placements`, `program.history()`, `program.at(revision)`.
- `program.render()` returns the whole program as audio. `program.scene(id)` gives a scene's range.

`review.occurrences(program_audio, sound, include_embedded=False)` returns the places a sound occurs. Each has the scene, positions in the scene and the program, the method, a score and `excerpt(before_ms=, after_ms=, tail=)`. The built-in recipe `@builtin/compare-sound --arg sound=ID` plays them.

## Added

### new:was-cue-128
The program MUST contain each active scene once, in the order of `project.scenes`, with its gaps. `add_scene(after=)` and `set_order` change that one order. Retiring a scene takes it out and keeps earlier programs playable. Restoring it puts it back in its place with its gap.

### new:was-cue-130
`set_order`, `set_gap`, `overlap` and `place` MUST change only what they name. A gap and an overlap at the same join fail, and so do scenes that aren't neighbors, a missing or repeated scene, or an overlap longer than a scene.

### new:was-cue-342
A sound placed after a scene MUST start at its offset from the end of that scene, and one placed before a scene at its offset from the scene's start. Offsets can be negative. Later changes to gaps, overlaps, order or length keep the offset.

### new:was-cue-343
A sound that ends after the last scene MUST extend the program. A position before the program's start fails. When the scene that a sound is anchored to changes its audio, the timing is flagged as it is within a scene.

### new:was-cue-135
A candidate MUST capture the whole program with its scenes, so that several arrangements can be compared and one applied. `listen` on a candidate from `project.candidate` plays its program, and on one from `scene.candidate` that scene's mix. The preview is the same audio as after applying.

### new:was-cue-137
`program.history()` MUST list every committed arrangement with its reason and changed scenes, and `program.at(revision)` returns it with its audio.

### new:was-cue-138
One scene's gap, overlaps and placements MUST be recoverable from an earlier arrangement with `program.restore(scene, revision)`, with everything else left as it is.

### new:was-cue-132
Every placement of the sound MUST be found at its exact position, in the scene and in the program, with its treatment. This works on staged work and on an earlier arrangement.

### new:was-cue-134
With `include_embedded=True`, places that only resemble the sound MUST be added in time order and marked as approximate with their score. A match inside a known placement or its tail isn't listed twice.

### new:unrecorded-scenes
Order, default gaps and absolute positions MUST be possible before every scene is recorded. An overlap with, or a placement anchored to, a scene without a recording fails and names the scene.

### new:program-ranges
Playing ten seconds of a program MUST decode only the scenes and sounds that are audible there, however long the program is, and equal the same ten seconds of the full render.

### new:retired-scene-sounds
A sound anchored to a retired scene MUST be listed as unresolved until it is moved or removed, and the program can't be rendered while there is one.

### new:program-coverage
Listening coverage MUST carry over between versions of the program by the same rule as in a scene, and between a scene and the program where the audio is identical.

## Modified

## Removed

## Decisions

- There is no gap before the first chapter unless one is set. A gap set for a chapter, including zero, replaces the default gap.

- A transition overlaps two adjacent chapters with an equal-power stereo crossfade. It replaces the default gap and conflicts with a positive gap set at the same boundary.

- An exported chapter is a slice of the mastered program, so it includes transitions, program placements and mastering.

## Notes

Moving a scene or changing a gap can change the sound under an open issue, so the rule from the issues change applies here too.

`set_order` changes what `project.scenes` returns, so a saved change that looped over the scenes is refused afterwards, as it is when a scene is added.
