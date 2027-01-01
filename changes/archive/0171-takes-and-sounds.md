---
audit_rounds: 1
module: cue
phase: applied
run: 20270101T014003-ab1d6db9d62784122f7fd644
set:
    depends_on:
        - audio
        - mix
        - providers
        - requests
        - script
        - store
---

## Motivation

Recordings and reusable sounds enter a project through a script, from a file the command line names or from audio that is already in the project. #72 begins here: a saved edit refers to stored audio and must never need to decode it.

## Interface

- `files["NAME"].audio` is the audio of a named file, also outside a project.
- `scene.add_take(job, audio, id=)`, `scene.select_take(job, take)`, `scene.take(job)`, `project.takes`, `project.take(id)`. A take has `audio`, `script`, `digest` and its origin.
- `project.add_sound(id, audio)`, `project.sounds`, `project.sound(id).audio`.
- `cue check` verifies recordings.

An `Audio` value has these operations. Times are milliseconds or `frames(n)`.

- `clip(start_ms, end_ms)`, `repeat(count, crossfade_ms=0)`, `remove(start_ms, end_ms, crossfade_ms=0)`.
- `insert(at_ms, audio, crossfade_ms=0)`, `replace(start_ms, end_ms, audio, crossfade_ms=0)`, `mix(other, at_ms=0)`.
- `gain(db)`, `fade(in_ms=0, out_ms=0)`, `envelope(start_ms, end_ms, gain_db, fade_ms=0)`.
- `lowpass(hz)`, `highpass(hz)`, `width(amount)`, `pan(position, end=None)`, `reflections([{"delay_ms", "gain_db", "pan", "lowpass_hz"}])`.
- `duration_ms` and `frames` give the length.

`audio.silence(ms)` and `audio.concat(clips, gap_ms=0, crossfade_ms=0)` make new values.

## Added

### CUE-444
`scene.add_take` MUST keep the file's exact bytes and format, so the take plays after the original file is gone. An added take is marked as imported and never gets a request, a receipt or a cost.

### CUE-445
The first take added for a job MUST become the selected one. A later take is kept next to it and changes nothing. A silent or damaged recording, a job the scene doesn't have, or an ID in use for other audio fails.

### CUE-446
`cue check scene:ID` MUST report for each job whether its selected take is missing, damaged or usable. It exits nonzero if any is missing or damaged, and never uses another take in its place.

### CUE-447
A take MUST keep the scene text it was recorded from in `take.script`. Passing that text to `set_script` and selecting the take brings back an earlier performance together with its words.

### CUE-448
`scene.select_take` MUST accept any take of the same scene and job, and keep all others. The impact shows whether the take was recorded from the scene's current text.

### CUE-449
Script times MUST be whole milliseconds, or exact frames through `frames(n)`, wherever a time is accepted. Clipping a clip gives the same frames as clipping the source once. An empty or invalid range fails and states the allowed range.

### CUE-450
`project.add_sound` MUST store exactly the given audio as a stereo sound with its origin, whether it comes from a file, a take or an edit. Silence fails. A later change to where it came from doesn't affect the sound.

### CUE-451
Saving an edit and applying any change MUST NOT decode audio, however long the project is. Both check that the stored files they refer to are present with their digests, and fail with `STALE_AUDIO_SOURCE` if one isn't.

### CUE-452
`files["NAME"].audio` MUST accept WAV and MP3, recognized by content. A damaged or unsupported file fails with its own code and names the file, before anything is staged.

### CUE-453
Adding a take or a sound MUST read its audio once to check it, without counting that toward the script's audio or time limits. An hour-long file can be added. Audio made from operations is written to a file by `cue run`, so applying the change decodes nothing.

## Modified

## Removed

## Decisions

- An integrated scene needs one recording of the complete performance. A layered scene needs a dialogue performance and one recording for each effect, ambience and music cue.

- Adding a take again with the same ID, scene, job and original bytes returns the existing take. Its first source path remains its provenance.

- A sound cue in a layered scene can't be named `performance`, because that ID belongs to the scene's dialogue recording.

- A strategy change that removes a recording job keeps the take that was selected for it.

- An imported performance belongs to the scene script in effect when it was first added.

- Restoring a named performance also restores the scene script it was recorded from, so evidence and approvals tied to that script can apply again.

- A layered sound cue still needs a recording when its strategy has no generation route for that kind of sound.

- Exporting a take copies its original bytes without conversion.

- `cue check scene:ID` returns `scene` and `jobs`. Each job includes `job`, `status` (`missing`, `damaged`, or `usable`) and its selected `take` ref when one exists.

- Selection impact lists affected selections in `take_selections`. Each entry has `scene`, `job`, `take` and the boolean `script_matches`.

- A take summary shows `origin`, `format` and `source_path`, and scripts can explicitly read `take.source_path`. A sound summary reports structured `origin` with `kind` (`file`, `take`, or `edit`), the file `path` or originating `take` ref when applicable.

- Named audio read failures use `DAMAGED_AUDIO` for malformed recordings and `UNSUPPORTED_AUDIO` for unrecognized formats. The script's native decoded-frame ceiling is `audio_frames` in `CUE_HOST_LIMITS` and `cue help limits`.

- Setting `CUE_AUDIO_STATS=1` adds an `audio_work` object to successful `run` and `apply` results. `decoded_frames` counts actual native source frames, including budget-exempt checks, and `validation_passes` counts full asset validation reads, including validation performed while writing an edited sound or take.

- A take added without an explicit ID receives a generated ID scoped by scene and recording job.

- The default script audio ceiling is 2,880,000 native frames. Opening an audio description and validating an asset for a take or sound are outside this ceiling.

## Notes

Delete `packages/cue/internal/media` once nothing uses it. Its replacements are in `mix`. Audio that a script makes from operations is stored as its recipe. It becomes a file only when it is added as a take or a sound, and `cue run` writes that file before it saves the change, so `cue apply` has nothing left to compute.

Targeted baseline evals compiled with `CGO_ENABLED=0` and provider keys unset. Each of CUE-444 through CUE-453 failed on its missing behavior. The existing CUE-018 and CUE-383 command-list evals passed. The baseline reported the expected skips for `Test_CUE_401_DefaultTakeResultsOmitDigestAndSamples`, `Test_CUE_424_InsertingSceneKeepsOtherSceneRecording`, `Test_CUE_427_RetiringSceneKeepsItsRecording`, and `Test_CUE_432_ReplacingOnlyWordsKeepsSelectedTake`. Their existing guards should stop skipping when the script help registers `scene.add_take`.

The audio probes exercise the command boundary with a one-frame decode budget, a sparse hour-long WAV that first has activity in its final frame, and missing or altered copies of retained files. They check actual frame and validation-pass counts. Derived PCM is observed before apply and its stored digest is checked again at apply.

The CUE-453 audit correction exercises `project.add_sound` with a ten-minute stereo WAV under a 100 ms script time limit. The eval requires the script to continue after adding the sound, one full validation pass during `run`, and no decoding during `apply` after deleting the source. The targeted eval compiled on the baseline with `CGO_ENABLED=0` and provider keys unset, then failed because the named input exceeded the baseline `file_bytes` limit.

The missing command, script methods, and persistence can be implemented in the writable `internal/command`, `internal/scripthost`, and `internal/project` zones. The existing public command facade is sufficient for the evals.

The implementation uses `mix` for lazy audio descriptions and for import, render and check decoding. Named inputs use random-access file handles for audio, with the byte ceiling applied when reading text or JSON. A preview links its validated audio into the project and records the byte digests needed to apply it. Save and apply verify those digests without decoding. Existing callers still use `internal/media`.

Focused evals passed for CUE-444 through CUE-453, CUE-018 and CUE-383 with `CGO_ENABLED=0` and provider keys unset. All four previously skipped take gates named above ran and passed.
## Provenance

- evals 2027-01-01T01:51:12.010705596Z agent=codex-gpt-6-2-sol-high delivery=host fireweed=0.3.2 playbook=8166530e0229b7590dd653f9fa89410297de4d1dc86a99a4be123a7c6c8208a6 tests=359 failing=21 passing=325
- audit 2027-01-01T01:51:42.659556139Z agent=codex-gpt-6-3-astra-high delivery=host fireweed=0.3.2 playbook=d07165ee60a1dfc33c7fb7539847425d0d782bf03907a858ad0efd72bb5ac5e3 tests=0 failing=0 passing=0
- evals 2027-01-01T01:54:35.22113055Z agent=codex-gpt-6-2-sol-high delivery=host fireweed=0.3.2 playbook=8166530e0229b7590dd653f9fa89410297de4d1dc86a99a4be123a7c6c8208a6 tests=360 failing=22 passing=325
- audit 2027-01-01T01:54:57.093343924Z agent=codex-gpt-6-3-astra-high delivery=host fireweed=0.3.2 playbook=d07165ee60a1dfc33c7fb7539847425d0d782bf03907a858ad0efd72bb5ac5e3 tests=0 failing=0 passing=0
- impl 2027-01-01T02:07:47.647668361Z agent=codex-gpt-6-2-sol-high delivery=host fireweed=0.3.2 playbook=207a5c2f00b27912675d61410b96197c1266336521f13d85cf071b47c901ffad tests=410 failing=0 passing=401

## Audit

No findings; checked CUE-444, CUE-445, CUE-446, CUE-447, CUE-448, CUE-449, CUE-450, CUE-451, CUE-452, CUE-453
