---
fixes:
    - CUE-635
    - CUE-641
module: cue
phase: applied
run: 20270102T045747-ed6252b91cfd35f607ce467c
---

## Motivation

A director records every sound of a layered scene and follows `cue next` to a published drama. Two of the sounds are missing from it, because nobody ever placed them. In another scene a line was rewritten after the recording, and the old words are in the delivery. Every check passed in both cases.

## Interface

A scene is unfinished in two more cases, in addition to a missing recording:

- **Unplaced sound.** An effect, ambience or music cue of a layered scene has a recording, and the scene never plays it.
- **Outdated recording.** The words, directions or sounds of a job were changed after its selected take was recorded. Approving that take for the current script accepts the difference.

`cue check` lists them under `unfinished`, each with its scene, job or cue, take and reason. `scene.status` and `project.status()` list the same entries. In `cue next`, an unplaced sound ranks with unresolved edits and an outdated recording with missing ones.

## Added

### CUE-676
A layered scene MUST report each effect, ambience or music cue that has a selected recording and isn't played in the scene. Placing its track, or audio made from its recording, resolves it, and so does removing the cue from the script.

### CUE-677
A scene MUST report each job whose script changed after its selected take was recorded, with the cues that differ. This applies to imported and generated takes. A current approval of that take settles it until the job's script changes again.

### CUE-678
While an active scene has an unplaced sound or an outdated recording, `cue check` of that scene or the program MUST list it and exit nonzero, and the scene can't be approved. `cue next` offers neither a render nor publishing for a target that contains it. `cue render` still works.

### CUE-679
For an unplaced sound, `cue next` MUST lead to a script that places it, which is `scene.suggest_mix` if the scene has no mix yet. For an outdated recording it leads to a new recording and says that approving the take keeps the old one.

## Modified

## Removed

## Decisions

- @spec(CUE-678) A check fails for a recording of different words even though its audio is intact. A stale approval alone still never fails a check.

- @spec(CUE-677) Whether a recording is outdated depends on the script inputs that a take's approval covers. A changed strategy, provider or reference alone never makes a recording outdated.

## Notes

Reproduced at `395386e` with imported recordings. In the first case, give a layered scene a dialogue performance and a bell, add a take for each, and place nothing. In the second, add a performance and then change a line. `cue check program`, `project.status()` and `cue next` report nothing in either case, and following `cue next` ends with a publishing script.

The gaps are in `packages/cue/internal/project/work_guidance.go` and in `describeWorkScene` in `work_status.go`. The plan already knows that a purchased take no longer matches its request, but it marks an imported one as `kept`. Leave the states of CUE-576 as they are.

`scene.suggest_mix` refuses a scene that already has a mix (CUE-506), so the script for a partly mixed scene places the one track that is missing. Run each printed script with its `fill` and apply it, until `cue next` moves on. Cover an integrated scene, whose sounds are part of the performance, a dialogue edit that doesn't affect a bell's own recording, and an accepted difference after a restart.

The reviewed CUE-432 fixture places `cue-1` for its two successful checks and removes the placement with the original cue. It still checks the original and restored `take:bell`, the new `cue-2` with a missing recording, and the exact saved script. The CUE-678 regression checks the unplaced `cue-1` and `take:bell` before removal and after restoration by explicit ID, with a successful check while the cue is absent. The CUE-446 fixture places its three recorded tracks before the successful check and preserves the missing, usable and damaged job assertions. The prior fixture corrections place bells before scene approval, and CUE-679 checks that the mix produced by the guidance actually plays the bell.

The reviewed CUE-495 fixture places the selected `knock` track after the timing assertions and repairs in the layered scene, immediately before the final successful check. The existing fixed placement uses a separate library bell. The reviewed CUE-668 fixture places the selected `echo` track after the runnable reuse and records the required consultative choice before applying the placement. Its final check still requires a usable recording with the selected local take. A separate CUE-678 regression checks that the unplaced echo produces a nonzero exit and an unfinished finding even while the recording is reported as usable with `take:unplaced-echo`.

With CGO disabled and provider keys unset, the focused baseline at `f7521c9` passed the corrected CUE-432, CUE-446, CUE-495 and CUE-668 fixtures. The new evals produced these fail-first results.

- CUE-635 sent the director to cast the voice in scene 08 before placing the recorded bell.
- CUE-641 omitted both findings from the program check, project status, scoped project status and scene property.
- CUE-676 omitted recorded effect, ambience and music cues from `unfinished` during successive placements. The integrated-scene control passed.
- CUE-677 omitted outdated imported dialogue, a generated performance with a changed integrated sound, and a layered sound with a changed description.
- CUE-678 returned success from scene and program checks with unfinished work and offered render guidance. It accepted approval of the unplaced-sound scene and then offered publishing. The restored-bell regression returned success with no finding both before removal and after restoration. The reused echo was reported as usable with the selected local take, and its check incorrectly returned success with no unfinished finding.
- CUE-679 supplied listening guidance for the unmixed scene and outdated take, and render guidance for the partly mixed scene. These tasks had no script to apply.

Implementation can use the disposable files in `internal/project` for recording and placement findings, approval, status and guidance. The public command and Starlark integration points are in `internal/command/delivery.go`, `internal/command/next.go`, `internal/scripthost/authoring.go` and `internal/scripthost/listening.go`.

`fireweed verify find-unfinished-scenes` passed in the evals phase with fail-first coverage for all six IDs.

The first implementation failed CUE-518 in both delegated and autonomous policy when it included unfinished findings in the scene version. Accepting an outdated take now clears the approval blocker for those same scene inputs. With CGO disabled and provider keys unset, all 37 focused evals passed across CUE-432, CUE-446, CUE-495, CUE-518, CUE-635, CUE-641, CUE-668 and CUE-676 through CUE-679. `fireweed verify --quick` passed in the implementation phase.

## Provenance

- evals 2027-01-02T05:03:32.663347688Z agent=codex-gpt-6-2-sol-high delivery=host fireweed=0.3.2 playbook=8166530e0229b7590dd653f9fa89410297de4d1dc86a99a4be123a7c6c8208a6 tests=1352 failing=19 passing=1333
- audit 2027-01-02T05:05:00.102260978Z agent=codex-gpt-6-3-astra-high delivery=host fireweed=0.3.2 playbook=d07165ee60a1dfc33c7fb7539847425d0d782bf03907a858ad0efd72bb5ac5e3 tests=0 failing=0 passing=0
- impl 2027-01-02T05:10:13.883617451Z agent=codex-gpt-6-2-sol-high delivery=host fireweed=0.3.2 playbook=207a5c2f00b27912675d61410b96197c1266336521f13d85cf071b47c901ffad tests=1352 failing=0 passing=1352

## Audit

No findings; checked CUE-676, CUE-677, CUE-678, CUE-679, CUE-635, CUE-641
