---
module: cue
---

## Motivation

A good performance with one bad pause is worth repairing. The agent works on an audio value and sets it as the scene's edit.

## Interface

- `scene.edit.audio` is the current edit, or the selected take if there is none.
- `scene.set_edit(audio)`, `scene.edit.remove()`.
- `scene.edit.history()` lists earlier edits, and `scene.edit.at(revision)` returns one. `cue listen edit:SCENE` plays the current one without placed sounds.
- The built-in recipe `@builtin/review-joins --arg scene=ID` plays each join.
- `cue render scene:ID` computes the whole scene, keeps it and returns `render:ID`.

## Added

### new:was-cue-092
`scene.set_edit` MUST accept audio that is made from the scene's own selected take, sounds in the project and silence. Reads later in the script see its new length and impact. A value that was taken from `scene.edit.audio` before doesn't change.

### new:was-cue-093
Applying an edit MUST store how it was made, keep the take unchanged and give a new process the same samples. If the take's file is missing or changed, the change can't be applied.

### new:was-cue-101
Audio of an earlier edit MUST stay playable and unchanged after newer edits, also when a comparison, an issue or a decision refers to it.

### new:was-cue-102
Setting an earlier edit again MUST make a new edit with the same audio, and leave the history as it was. `scene.edit.history()` gives each edit's revision, reason and whether it is current.

### new:was-cue-103
An edit's audio MUST map each range to the source ranges it came from, including both sides of a crossfade, and mark inserted silence.

### new:was-cue-086
`cue check scene:ID` MUST report an edit's length, peak, loud cuts and overloads, and exit nonzero when it overloads.

### new:was-cue-104
Listening coverage of an edited scene MUST carry over to a later edit exactly where the audio is unchanged, including where it moved. New joins and changed audio need another listen.

### new:take-replaced
Selecting another take MUST leave an edit that was made from the old one unused, and list it in the impact. The scene then plays the new take until the edit is set again.

### new:render-scene
`cue render scene:ID` MUST store the finished scene as audio and return its ID, length, digest and peak. The same scene gives the same render. A scene without a usable recording, or one that overloads, fails with the reason and stores nothing.

## Modified

## Removed

## Decisions

- When edited audio splits, shortens or repeats a line's source range, keep it as one occurrence and report each surviving part on the edited audio's clock.

- In edited or assembled audio, use a confirmed line's mapped position only if the whole line survives. A partly removed line needs new offsets.

## Notes
