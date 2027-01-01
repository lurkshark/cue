---
module: cue
fixes:
  - CUE-431
  - CUE-447
---

## Motivation

A director exports a scene's script, corrects one word and sets it again. Every start time that was given to a line disappears without a message, and the recording request changes with it. An existing recording then no longer matches, so the scene could be paid for twice.

## Interface

A line in a script text can carry its start time, in the same form as a sound or a pause. It goes after the ID and before the direction.

```text
@iris #iris-01 at 500ms (warm)
Dad had a particular way of ringing the bell.
```

`scene.script.text`, `cue export` and `take.script` write it for each line that has one, and `set_script` reads it. Leaving it out of the text removes the start time, as it does for a sound. A malformed or negative time fails like any other bad line.

## Added

## Modified

## Removed

## Decisions

- @spec(CUE-431) A line's start time is written as `at Nms` between its ID and its direction, as it is for sounds and pauses.

## Notes

Reproduced at `395386e`. Add a line with `scene.say(..., at_ms=100)`, then run `scene.set_script(scene.script.text)`. The run saves a change that removes `at_ms` and changes the request digest, although CUE-431 says it stages nothing.

`ScriptText` in `packages/cue/internal/project/screenplay.go` writes `StartMS` only for the other kinds of cue, and `dialogueHeader` has no syntax for it. Check lines with and without a direction, an ID or a time, and a direction that itself contains `at 500ms`. Compare the request digest before and after the round trip, and go back to an earlier take with its `take.script`. Update the script format in `cue help`.
