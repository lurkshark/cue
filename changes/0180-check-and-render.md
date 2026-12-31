---
module: cue
---

## Motivation

Measuring an hour of audio takes longer than a script may run. `cue check` and `cue render` do that work on the committed project, show progress and keep finished parts, so an interrupted run continues where it stopped. While they work, everything else has to keep working.

## Interface

- `program.set_delivery(loudness=, true_peak=)` or `set_delivery(gain_db=, peak=)`.
- `cue check [REF ...]` and `cue render [REF ...]`. `REF` is `scene:ID` or `program`. Without one, both take the whole project.
- `cue render` returns `render:ID` for each result. `project.renders`, `render.audio`, `render.scenes`.
- `cue check render:ID --cold` computes a render again from the originals.
- `program.master()` returns the finished program as audio.

## Added

### new:was-cue-129
`cue check program` MUST return the length, digest, loudness and peaks, each scene's range and every problem, and keep no render. `cue render program` returns the same values for the same project, and keeps the master and each scene.

### new:was-cue-139
Delivery settings MUST belong to the program, so a check, a render and a script use the same ones. Without settings the level isn't changed. Audio that exceeds full scale or the peak setting is refused with the gain that would fit.

### new:was-cue-154
Repeating a check or a render of an unchanged project MUST reuse the finished parts and decode no source. After a change to one scene, only that scene and what overlaps it is computed again.

### new:was-cue-155
A finished part that is missing or damaged MUST be computed again without being asked. No cached part ever changes a result.

### new:was-cue-157
A cold check MUST compute a render from the original recordings without cached parts, and report whether it is identical.

### new:was-cue-237
A check and a render MUST report loudness and true peak for the finished program and for each scene's part of it. They inform and never block.

### new:was-cue-240
With a loudness target, the delivered program MUST meet it within 0.5 LU and stay under the true peak ceiling. A target that can't be reached fails with `LOUDNESS_UNREACHABLE` and the loudest one that can.

### new:was-cue-242
A loudness target together with a gain, or a value outside its range, MUST fail in the script with `INVALID_DELIVERY` and the allowed range.

### new:was-cue-311
While a check, a render or a long listen computes audio, other commands MUST be able to read and change the project, and a provider's recording can arrive.

### new:was-cue-313
A check or a render MUST describe the project as it was when it started, and give that revision. If the project changed meanwhile, the render is kept and marked as out of date.

### new:progress
`cue check` and `cue render` MUST write progress to stderr at least every five seconds, with the part and the share done. Stdout has only the final result.

### new:interrupted-work
After an interrupted check or render, running it again MUST reuse every part that was finished. Two at the same time both succeed, and neither sees a partial file.

### new:hour-long-program
Checking and rendering a one-hour program with 40 scenes MUST work within 512 MiB of memory.

### new:listen-to-renders
`cue listen` MUST accept `program` and `render:ID`, and with `--scene ID` or `--stem NAME` that part of a render. A page of a stored render is played from its file, however long it is. `review.occurrences` accepts `render.audio`.

### new:master-in-script
`program.master()` MUST return the program with its delivery settings applied, with the same samples as `cue render program`. If that is more work than a script may do, `LIMIT_EXCEEDED` names `cue render`.

## Modified

## Removed

## Decisions

- A saved render stays playable and exportable after its inputs change, and is marked stale.

- Identify a finished audio part by its inputs and the renderer version, and verify its bytes before reuse.

- Missing or altered audio fails a program check, which still reports everything it found. Stale approvals and billing holds never make intact audio fail.

- A render records the takes used in each chapter, so a later change of selection can be traced.

- A lost or altered take that the program doesn't use has no effect on whether a delivery is sound.

## Notes

Cached parts belong to the project and can be deleted at any time. Keep the snapshot approach from `packages/cue/internal/project/program_inputs.go`, which reads the catalog first and computes audio without holding it. Any temporary copy of project data must be readable only by the user and removed when the command ends.
