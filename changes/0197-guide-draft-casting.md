---
module: cue
fixes:
  - CUE-635
---

## Motivation

A writer can sketch a scene before casting it. When the project has no voices, the suggested first line looks up a voice that cannot exist. There is no value the writer can supply for `voice_id` that lets this script work.

## Interface

With a draft missing dialogue and an empty cast, have `cue next` lead to creating a voice before using it. The task may add the first line in the same preview. Supply all required inputs through `fill`. Continue to use existing voices when the project already has a cast.

## Added

## Modified

## Removed

## Decisions

## Notes

Start with a story, all brief answers and `integrated-scene@2`. Add a scene with a title, the story and a beat. Leave `project.voices` empty. At `395386e`, the suggested script calls `project.voice(args["voice_id"])`. Running it with `iris`, `Morning`, `hello` and `pleased` for the listed fields returns `VOICE_NOT_FOUND`.

Exercise both project and scene guidance. Follow the printed commands, applying previews with a reason, until the scene has dialogue. Check that the next task advances and that an existing cast needs no duplicate voice.
