---
module: cue
fixes:
  - CUE-635
  - CUE-641
---

## Motivation

A director records every sound of a layered scene and follows `cue next` to a published drama. Two of the sounds are missing from it, because nobody ever placed them. In another scene a line was rewritten after the recording, and the old words are in the delivery. Every check passed in both cases.

## Interface

A scene is unfinished in two more cases, in addition to a missing recording:

- **Unplaced sound.** An effect, ambience or music cue of a layered scene has a recording, and the scene never plays it.
- **Outdated recording.** The words, directions or sounds of a job were changed after its selected take was recorded. Approving that take for the current script accepts the difference.

`cue check` lists them under `unfinished`, each with its scene, job or cue, take and reason. `scene.status` and `project.status()` list the same entries. In `cue next`, an unplaced sound ranks with unresolved edits and an outdated recording with missing ones.

## Added

### new:report-unplaced-sounds
A layered scene MUST report each effect, ambience or music cue that has a selected recording and isn't played in the scene. Placing its track, or audio made from its recording, resolves it, and so does removing the cue from the script.

### new:report-outdated-recordings
A scene MUST report each job whose script changed after its selected take was recorded, with the cues that differ. This applies to imported and generated takes. A current approval of that take settles it until the job's script changes again.

### new:block-unfinished-scenes
While an active scene has an unplaced sound or an outdated recording, `cue check` of that scene or the program MUST list it and exit nonzero, and the scene can't be approved. `cue next` offers neither a render nor publishing for a target that contains it. `cue render` still works.

### new:guide-unfinished-scenes
For an unplaced sound, `cue next` MUST lead to a script that places it, which is `scene.suggest_mix` if the scene has no mix yet. For an outdated recording it leads to a new recording and says that approving the take keeps the old one.

## Modified

## Removed

## Decisions

- @spec(new:block-unfinished-scenes) A check fails for a recording of different words even though its audio is intact. A stale approval alone still never fails a check.

- @spec(new:report-outdated-recordings) Whether a recording is outdated depends on the script inputs that a take's approval covers. A changed strategy, provider or reference alone never makes a recording outdated.

## Notes

Reproduced at `395386e` with imported recordings. In the first case, give a layered scene a dialogue performance and a bell, add a take for each, and place nothing. In the second, add a performance and then change a line. `cue check program`, `project.status()` and `cue next` report nothing in either case, and following `cue next` ends with a publishing script.

The gaps are in `packages/cue/internal/project/work_guidance.go` and in `describeWorkScene` in `work_status.go`. The plan already knows that a purchased take no longer matches its request, but it marks an imported one as `kept`. Leave the states of CUE-576 as they are.

`scene.suggest_mix` refuses a scene that already has a mix (CUE-506), so the script for a partly mixed scene places the one track that is missing. Run each printed script with its `fill` and apply it, until `cue next` moves on. Cover an integrated scene, whose sounds are part of the performance, a dialogue edit that doesn't affect a bell's own recording, and an accepted difference after a restart.
