---
module: cue
---

## Motivation

Measuring an hour of audio takes longer than a script may run. `cue check` and `cue render` show progress and keep finished parts, so an interrupted run continues where it stopped. While they work, everything else has to keep working.

## Interface

- `cue check` and `cue render` write progress to stderr and reuse finished parts.
- `cue check render:ID --cold` computes a render again from the originals.

## Added

### new:was-cue-154
Repeating a check or a render of an unchanged project MUST reuse the finished parts and decode no source. After a change to one scene, only that scene and what overlaps it is computed again.

### new:was-cue-155
A finished part that is missing or damaged MUST be computed again without being asked. No cached part ever changes a result.

### new:was-cue-157
A cold check MUST compute a render from the original recordings without cached parts, and report whether it is identical.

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

## Modified

## Removed

## Decisions

- Identify a finished audio part by its inputs and the renderer version, and verify its bytes before reuse.

## Notes

Cached parts belong to the project and can be deleted at any time. Keep the snapshot approach from `packages/cue/internal/project/program_inputs.go`, which reads the catalog first and computes audio without holding it. Any temporary copy of project data must be readable only by the user and removed when the command ends.

Limiting is slow: one minute of audio with constant peaks took about 1.5 seconds for each pass. For evals of an hour, use quiet audio that needs no limiting. Use at most two minutes of audio to test limiting.
