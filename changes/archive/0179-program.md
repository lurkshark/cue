---
module: cue
phase: applied
run: 20270101T061144-33fee82519be8e49bc31c01e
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

### CUE-532
The program MUST contain each active scene once, in the order of `project.scenes`, with its gaps. `add_scene(after=)` and `set_order` change that one order. Retiring a scene takes it out and keeps earlier programs playable. Restoring it puts it back in its place with its gap.

### CUE-533
`set_order`, `set_gap`, `overlap` and `place` MUST change only what they name. A gap and an overlap at the same join fail, and so do scenes that aren't neighbors, a missing or repeated scene, or an overlap longer than a scene.

### CUE-534
A sound placed after a scene MUST start at its offset from the end of that scene, and one placed before a scene at its offset from the scene's start. Offsets can be negative. Later changes to gaps, overlaps, order or length keep the offset.

### CUE-535
A sound that ends after the last scene MUST extend the program. A position before the program's start fails. When the scene that a sound is anchored to changes its audio, the timing is flagged as it is within a scene.

### CUE-536
A candidate MUST capture the whole program with its scenes, so that several arrangements can be compared and one applied. `listen` on a candidate from `project.candidate` plays its program, and on one from `scene.candidate` that scene's mix. The preview is the same audio as after applying.

### CUE-537
`program.history()` MUST list every committed arrangement with its reason and changed scenes, and `program.at(revision)` returns it with its audio.

### CUE-538
One scene's gap, overlaps and placements MUST be recoverable from an earlier arrangement with `program.restore(scene, revision)`, with everything else left as it is.

### CUE-539
Every placement of the sound MUST be found at its exact position, in the scene and in the program, with its treatment. This works on staged work and on an earlier arrangement.

### CUE-540
With `include_embedded=True`, places that only resemble the sound MUST be added in time order and marked as approximate with their score. A match inside a known placement or its tail isn't listed twice.

### CUE-541
Order, default gaps and absolute positions MUST be possible before every scene is recorded. An overlap with, or a placement anchored to, a scene without a recording fails and names the scene.

### CUE-542
Playing ten seconds of a program MUST decode only the scenes and sounds that are audible there, however long the program is, and equal the same ten seconds of the full render.

### CUE-543
A sound anchored to a retired scene MUST be listed as unresolved until it is moved or removed, and the program can't be rendered while there is one.

### CUE-544
Listening coverage MUST carry over between versions of the program by the same rule as in a scene, and between a scene and the program where the audio is identical.

## Modified

## Removed

## Decisions

- There is no gap before the first chapter unless one is set. A gap set for a chapter, including zero, replaces the default gap.

- A transition overlaps two adjacent chapters with an equal-power stereo crossfade. It replaces the default gap and conflicts with a positive gap set at the same boundary.

- An exported chapter is a slice of the mastered program, so it includes transitions, program placements and mastering.

- `program.scene(id)` exposes `start_ms` and `end_ms` on the program clock. `program.at(revision)` accepts the commit revision from `program.history()` and uses the same `render()` method as the current arrangement.

- An occurrence's `at_ms` is on the program clock and `scene_ms` is on the attributed scene's clock. Exact matches have method `placement` and expose the placement settings in `treatment`. Embedded matches have `approximate=True` and a numeric `score`.

- Program listening coverage appears in `program.listening` and `project.status()` at stage `program`, using the same fields as scene listening coverage.

- A program placement with `until="end"` repeats to the end of the chapter timeline before program placement tails. Program ducking uses the assembled dialogue with chapter gaps and crossfades.

## Notes

Moving a scene or changing a gap can change the sound under an open issue, so the rule from the issues change applies here too.

`set_order` changes what `project.scenes` returns, so a saved change that looped over the scenes is refused afterwards, as it is when a scene is added.

- The offline command evals cover CUE-532 through CUE-544. The program issue case checks that gap and order edits name an overlapping open issue, that apply rechecks a report filed after preview, that a gap beyond the issue may still be edited, and that an edit naming the issue can apply after the remedy is chosen.
- The existing CUE-393 scene-order case becomes due when `program.set_order` appears in help. Its original stale-change, changed-collection and unchanged-revision assertions remain in place.
- The stored chapter comparison uses the existing help guard on `program.master` from 0180 (`check-and-render`). Its export subtest also guards on `export` from 0182 (`deliver`). The active 0179 evals independently check scene ranges, exact stereo transition samples and program placements.
- With `CGO_ENABLED=0` and provider credentials unset, the focused baseline run compiled and failed with the expected missing `project.program` operation in every assigned ID from CUE-532 through CUE-544. The existing scene-order gate and the stored chapter case skipped on the baseline.
- Temporary baseline fixture probes verified constant stereo samples, exact stereo playback across the existing 3500 ms page cap and 2000 ms overlap, and offset playback from a script audio ID. The existing waveform matcher found all four copies in the CUE-540 fixture at 180, 500, 650, and 1000 ms, including the copy at the scheduled placement and its delayed return. The scene placement exposes the direct ending at 620 ms and the tail ending at 770 ms.
- The implementation can use the existing argv facade, script members in `internal/scripthost`, command routing in `internal/command`, and staging, history and range playback in `internal/project`. The evals need no temporary interface behavior.

- The prior implementation disputed the CUE-538 scene order assertion because it expected scenes 07 through 10 after restoring scene 08. Review of the fixture confirmed it creates and records scenes 07 through 11, never retires any of them, and checks that scene 11 spans 1705 to 2105 ms after the restore. CUE-532 requires the program to contain each active scene in `project.scenes` order, and CUE-538 preserves the arrangement outside the named scene. The expected order now includes scene 11. The case retains all assertions, including the exact order and scene 11 range.
- On the restarted 0178 baseline at `ceddbe2`, `go test ./packages/cue/evals -run '^Test_CUE_(393|53[2-9]|54[0-4])_' -count=1 -v` compiled and produced 15 expected `SCRIPT_ERROR` failures for missing `project.program`, covering all 13 assigned IDs. It also reported six passes and three prerequisite skips. The run used `CGO_ENABLED=0` with `OPENROUTER_API_KEY` and `FAL_KEY` unset.
- The focused implementation run passed CUE-532 through CUE-544 and the existing CUE-393 scene-order case. The chapter delivery and spending checks remain gated on their later changes.
- A separate two-chapter playback probe combined a dialogue gap and a ducked scene sound in the first chapter. A 100 ms excerpt of the second chapter decoded exactly 4,800 frames under a 4,800-frame budget and matched the full stereo render. Clips through the first chapter's gap and ducking matched the corresponding full-render samples as well. Program placement probes verified range-limited ducking and that `until="end"` follows a changed chapter gap.
- A separate coverage probe used canceling stereo layers to change the recipe while preserving the exact samples. It retained 6,000 heard frames after the chapter moved and retained no frames when a layer's gain changed the samples. Coverage also followed identical audio in both directions between the scene and program. Arrangement saves and applies reported zero decoded frames with a one-frame budget.
- Use `scene.place` for live tracks, scene gaps and take markers. Program placements take retained audio with an absolute position or a scene boundary.

## Provenance

- evals 2027-01-01T06:14:28.429142104Z agent=codex-gpt-6-2-sol-high delivery=host fireweed=0.3.2 playbook=8166530e0229b7590dd653f9fa89410297de4d1dc86a99a4be123a7c6c8208a6 tests=711 failing=15 passing=690
- audit 2027-01-01T06:15:01.097230439Z agent=codex-gpt-6-3-astra-high delivery=host fireweed=0.3.2 playbook=d07165ee60a1dfc33c7fb7539847425d0d782bf03907a858ad0efd72bb5ac5e3 tests=0 failing=0 passing=0
- impl 2027-01-01T06:32:59.620187041Z agent=codex-gpt-6-2-sol-high delivery=host fireweed=0.3.2 playbook=207a5c2f00b27912675d61410b96197c1266336521f13d85cf071b47c901ffad tests=719 failing=0 passing=714

## Audit

No findings; checked CUE-532, CUE-533, CUE-534, CUE-535, CUE-536, CUE-537, CUE-538, CUE-539, CUE-540, CUE-541, CUE-542, CUE-543, CUE-544
