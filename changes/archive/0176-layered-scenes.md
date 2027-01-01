---
audit_rounds: 1
module: cue
phase: applied
run: 20270101T041246-5525df1ff21fe6f8d126c97b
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

### CUE-500
A gap MUST open at a quiet point of the dialogue and move everything later in the scene by its length, once. The dialogue is otherwise unchanged. A gap at a point that isn't quiet is reported with a quieter point nearby.

### CUE-501
`scene.place` MUST also accept `scene.track(cue)`. A placed track plays that cue's selected recording with its current edit, also after either changes, while placed audio never changes. Its position can also be a gap. If the recording is missing, the check fails and names the cue.

### CUE-502
Sounds placed with `at=gap` MUST play one after the other in the order they were placed, each `offset_ms` after the end of the one before. A gap without `ms` lasts until the last one ends plus `hold_ms`, so trimming a sound shortens it. A gap with `ms` has exactly that length, and sounds that don't fit fail. A sound's reflections can run on under the speech.

### CUE-503
With `until`, a sound MUST repeat and end exactly at the start of that line or gap, or at the scene's end, also after the point moves. Too little material for the crossfade, or an end before the start, fails.

### CUE-504
`duck_db` MUST lower only that sound while someone speaks in the scene's dialogue. The placement reports the intervals that it found.

### CUE-505
`cue render scene:ID --stems` MUST keep stems of equal length that add up exactly to `unscored`, and with music to `master`.

### CUE-506
`suggest_mix` MUST stage gaps and placements for every recorded cue, from marks, transcripts and quiet points. What it couldn't settle is returned as uncertain and stays unresolved. It never adds a mark or replaces a mix that exists.

### CUE-507
Changing one gap, offset or level MUST leave every other part of the mix as it was, except that later speech and what is anchored to it move once. A level never moves anything.

### CUE-508
In a layered scene, `scene.edit` MUST mean the dialogue performance. `scene.track(cue).edit` reads, sets and removes the edit of one sound recording in the same way and leaves the other recordings unchanged.

## Modified

## Removed

## Decisions

- A layer must start between the beginning of the chapter and the end of its dry dialogue, inclusive. It may play past that end.

- A layer inserted in a gap is offset from the gap's start or the preceding layer's direct end. The gap's final hold follows the last direct end.

- Gap cuts strictly increase on the performance's clock and never cut through a confirmed line, even with a fade. An inserted gap or unfaded interior cut must fall where both channels are quiet, about −50 dBFS.

- Detect speech for ducking in the finished dry dialogue, using windows aligned to the start of the chapter. Keep detected speech separate from confirmed line times.

- Suggest a cut for an effect only at a single quiet interval between its neighboring lines, within 750 ms of the preceding line's end. Without a unique cut, stage the effect as unresolved.

- Suggested ambience starts at chapter zero and loops to dry dialogue end. Suggested music plays once from an existing point mark or from chapter zero.

- A loop placed inside a gap requires a fixed gap length because a later loop endpoint would also move with an automatic gap.

## Notes

- The cue evals exercise all nine assigned IDs through the public command interface with generated stereo PCM and an offline transport. `CGO_ENABLED=0 go test ./packages/cue/evals -run '^Test_CUE_50[0-8]_' -count=1` compiled and reached behavioral failures for CUE-500 through CUE-508 with provider credentials unset. The baseline lacks the gap, track, and suggestion operations, and its check accepts a layered placement that starts beyond the dry dialogue.

- Implementation can extend the script operations in `packages/cue/internal/scripthost/scene_mix.go` and `edits.go`, mix preparation and storage in `packages/cue/internal/project/script_mix.go`, `layered_mix.go`, and `layered_store.go`, the dialogue timeline in `packages/cue/internal/media/dialogue_mix.go`, and render argument handling in `packages/cue/internal/command/run.go`. The declared Go facade needs no changes.

- The CUE-506 audit correction checks the staged sound reference for each of the six recorded cues, including `air` and `music`. With provider credentials unset, `CGO_ENABLED=0 go test ./packages/cue/evals -run '^Test_CUE_506_' -count=1` compiled and both CUE-506 cases failed because the baseline has no `scene.suggest_mix` operation.

- Implementation uses the placement and edit recipes for layered scenes. It snapshots named audio, retains live track references, measures cut safety and ducking when checking or listening, and keeps sample-aligned stems through the retained render path.

- With provider credentials unset and CGO disabled, the focused cue evals passed for CUE-500 through CUE-508 and the help, editing, placement and listening contracts exercised by CUE-018, CUE-399, CUE-402, CUE-404 and CUE-481 through CUE-499. Three temporary overlay evals also passed. They covered cue objects and bare IDs for `scene.track`, a fixed audio snapshot beside the live edit, zero decoded frames and validation passes in both preview and apply, a loop kept inside a fixed gap, and attested listening coverage following unchanged dialogue after a gap was inserted.

## Provenance

- evals 2027-01-01T04:24:04.782967943Z agent=codex-gpt-6-2-sol-high delivery=host fireweed=0.3.2 playbook=8166530e0229b7590dd653f9fa89410297de4d1dc86a99a4be123a7c6c8208a6 tests=565 failing=22 passing=530
- audit 2027-01-01T04:24:35.444342721Z agent=codex-gpt-6-3-astra-high delivery=host fireweed=0.3.2 playbook=d07165ee60a1dfc33c7fb7539847425d0d782bf03907a858ad0efd72bb5ac5e3 tests=0 failing=0 passing=0
- evals 2027-01-01T04:27:18.785537871Z agent=codex-gpt-6-2-sol-high delivery=host fireweed=0.3.2 playbook=8166530e0229b7590dd653f9fa89410297de4d1dc86a99a4be123a7c6c8208a6 tests=565 failing=22 passing=530
- audit 2027-01-01T04:27:40.39034737Z agent=codex-gpt-6-3-astra-high delivery=host fireweed=0.3.2 playbook=d07165ee60a1dfc33c7fb7539847425d0d782bf03907a858ad0efd72bb5ac5e3 tests=0 failing=0 passing=0
- impl 2027-01-01T04:47:33.708368878Z agent=codex-gpt-6-2-sol-high delivery=host fireweed=0.3.2 playbook=207a5c2f00b27912675d61410b96197c1266336521f13d85cf071b47c901ffad tests=567 failing=0 passing=554

## Audit

No findings; checked CUE-500, CUE-501, CUE-502, CUE-503, CUE-504, CUE-505, CUE-506, CUE-507, CUE-508
