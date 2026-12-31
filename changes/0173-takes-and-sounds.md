---
module: cue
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

An `Audio` value has the operations of the `mix` module, with times in milliseconds or `frames(n)`: `clip`, `concat`, `repeat`, `insert`, `remove`, `replace`, `gain`, `fade`, `lowpass`, `highpass`, `width`, `pan`, `reflections` and `envelope`.

`audio.silence(ms)` and `audio.concat(clips, gap_ms=, crossfade_ms=)` make new values. `Audio.mix(other, at_ms=)` adds one to another. `Audio.duration_ms` and `Audio.frames` give the length.

## Added

### new:was-cue-028
`scene.add_take` MUST keep the file's exact bytes and format, so the take plays after the original file is gone. An added take is marked as imported and never gets a request, a receipt or a cost.

### new:was-cue-029
The first take added for a job MUST become the selected one. A later take is kept next to it and changes nothing. A silent or damaged recording, a job the scene doesn't have, or an ID in use fails.

### new:was-cue-030
`cue check scene:ID` MUST report for each job whether its selected take is missing, damaged or usable. It exits nonzero if any is missing or damaged, and never uses another take in its place.

### new:was-cue-066
A take MUST keep the scene text it was recorded from in `take.script`. Passing that text to `set_script` and selecting the take brings back an earlier performance together with its words.

### new:was-cue-068
`scene.select_take` MUST accept any take of the same scene and job, and keep all others. The impact shows whether the take was recorded from the scene's current text.

### new:was-cue-081
Script times MUST be whole milliseconds, or exact frames through `frames(n)`, wherever a time is accepted. Clipping a clip gives the same frames as clipping the source once. An empty or invalid range fails and states the allowed range.

### new:was-cue-107
`project.add_sound` MUST store exactly the given audio as a stereo sound with its origin, whether it comes from a file, a take or an edit. Silence fails. A later change to where it came from doesn't affect the sound.

### new:save-decodes-nothing
Saving or applying a change MUST NOT decode audio, however long the project is. It checks that the stored files it refers to are present with their digests, and fails with `STALE_AUDIO_SOURCE` if one isn't.

### new:audio-budget
Playing or measuring in a script MUST count only the audio decoded for that range. A ten-second clip near the end of an hour of audio works within the default limits. When the budget runs out, `LIMIT_EXCEEDED` names `cue check` or `cue render` if either can do the work.

### new:file-audio
`files["NAME"].audio` MUST accept WAV and MP3, recognized by content. A damaged or unsupported file fails with its own code and names the file, before anything is staged.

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

## Notes

Delete `packages/cue/internal/media` once nothing uses it. Its replacements are in `mix`. Audio that a script makes from operations is stored as its recipe. It becomes a file only when it is added as a take or a sound, and `cue run` writes that file before it saves the change, so `cue apply` has nothing left to compute.
