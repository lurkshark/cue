---
module: cue
---

## Motivation

The 27-scene production ended with a coda that starts 950 ms after the last spoken scene. A program sound can be placed at a fixed time or relative to a scene's start, but not its end. If the last scene is recut, the coda overlaps the ending or leaves too long a pause, and the director has to work out its position again. A closing score or a sound between scenes should follow the end of the scene it belongs to.

## Interface

A placement in a program edit accepts `anchor`, either `"start"` or `"finish"`, next to `chapter` and `offset_ms`. This covers `Program.edit`, `Program.at` and `Program.set_edit`.

## Added

### new:program-finish-anchor
A program placement with `anchor: "finish"` MUST start `offset_ms` after the end of its chapter, or before it if the offset is negative. The end is the chapter's `end_frame` in the manifest, including when the next chapter overlaps it. Program placements, gaps and the master don't move it. A sound that ends after the last chapter extends the program, as it does today.

### new:program-finish-moves
When a gap, an overlap, the order or the length of a chapter changes, a placement anchored to a finish MUST keep its offset from that chapter's end. If the chapter's own dry audio changed, the placement needs a current dry pin first, as one anchored to a start does.

### new:program-anchor-default
Without `anchor`, or with `"start"`, a chapter placement MUST behave as before. Saved edits keep their digests, renders, reviews and approvals, and an edit read back has `anchor` only if the placement uses `"finish"`.

### new:program-anchor-refusals
Another value for `anchor`, or `anchor` together with `at_ms`, MUST fail with `INVALID_PLACEMENT`. So does an offset that starts the sound before the program does. The saved edit is unchanged.

### new:program-anchor-documented
`cue api Program` and `cue help assemble` MUST explain how to place a closing sound after the last scene with `anchor: "finish"`.

## Modified

## Removed

## Decisions

- anchor-to-finish: The value is `finish` because layered drafts already use `start` and `finish`.
- anchor-to-finish: The mix plan file proposed in #51 is left out. Scripts already set scene gain, fades, gaps, placements and the loudness target, and a second format would have to repeat their rules.

## Notes

From issue #51. In a test, a sound placed 950 ms after the end of a two-scene program extended it to the sound's last frame, and program checks already report loudness for each chapter. Trailing silence, gain suggestions and level changes between scenes are left out.

`resolveProgramPlacements` in `project/program.go` adds the offset to the chapter's start frame. `programPlacement` in `project/program_edit.go` is what a saved edit contains, so a new field must be omitted when it isn't used, or old edits get a new fingerprint. `delivery_handoff.go` and `program_repair.go` also read a placement's chapter.
