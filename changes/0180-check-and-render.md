---
module: cue
---

## Motivation

A program needs one set of delivery settings that a check, a render and a script all use. `cue check` and `cue render` then measure and store the finished program.

## Interface

- `program.set_delivery(loudness=, true_peak=)` or `set_delivery(gain_db=, peak=)`.
- `cue check [REF ...]` and `cue render [REF ...]`. `REF` is `scene:ID` or `program`. Without one, both take the whole project.
- `cue render` returns `render:ID` for each result. `project.renders`, `render.audio`, `render.scenes`.
- `program.master()` returns the finished program as audio.

## Added

### new:was-cue-129
`cue check program` MUST return the length, digest, loudness and peaks, each scene's range and every problem, and keep no render. `cue render program` returns the same values for the same project, and keeps the master and each scene.

### new:was-cue-139
Delivery settings MUST belong to the program, so a check, a render and a script use the same ones. Without settings the level isn't changed. Audio that exceeds full scale or the peak setting is refused with the gain that would fit.

### new:was-cue-237
A check and a render MUST report loudness and true peak for the finished program and for each scene's part of it. They inform and never block.

### new:was-cue-240
With a loudness target, the delivered program MUST meet it within 0.5 LU and stay under the true peak ceiling. A target that can't be reached fails with `LOUDNESS_UNREACHABLE` and the loudest one that can.

### new:was-cue-242
A loudness target together with a gain, or a value outside its range, MUST fail in the script with `INVALID_DELIVERY` and the allowed range.

### new:listen-to-renders
`cue listen` MUST accept `program` and `render:ID`, and with `--scene ID` or `--stem NAME` that part of a render. A page of a stored render is played from its file, however long it is. `review.occurrences` accepts `render.audio`.

### new:master-in-script
`program.master()` MUST return the program with its delivery settings applied, with the same samples as `cue render program`. If that is more work than a script may do, `LIMIT_EXCEEDED` names `cue render`.

## Modified

## Removed

## Decisions

- A saved render stays playable and exportable after its inputs change, and is marked stale.

- Missing or altered audio fails a program check, which still reports everything it found. Stale approvals and billing holds never make intact audio fail.

- A render records the takes used in each chapter, so a later change of selection can be traced.

- A lost or altered take that the program doesn't use has no effect on whether a delivery is sound.

## Notes
