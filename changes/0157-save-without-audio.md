---
bases:
    CUE-131: 900591b7
    CUE-343: ddb1e8fd
    CUE-348: 10ea2f1c
module: cue
---

## Motivation

In a 14-scene production, `run --apply` refused the script that places the score with `LIMIT_EXCEEDED`, although the preview had passed. A 27-scene production couldn't move one scene for the same reason. Both had to be mixed outside Cue. A script is the only way to save an order, an overlap or program music, so today no program longer than about six minutes can be finished in Cue.

Saving a program edit records a decision, and SYSTEM.md keeps a decision independent of a render. Cue nevertheless decodes every scene to save one, and mixes the whole program if it has overlaps or placements. This change makes the save use what the project already knows about each recording.

## Interface

`run --apply` saves an edit from `Program.set_edit` without decoding audio. `dry_pins` stays in the edit, but Cue fills it in. A pin now identifies the performance itself, so it is no longer the chapter's `dry_digest`. No commands or fields are added.

## Added

### new:save-without-audio
Applying a script that changes only the program edit MUST decode no audio, whatever the program's length. It succeeds with `decoded_frames` lowered to 1 in `CUE_HOST_LIMITS`, for an edit that sets the order, gaps, overlaps and placements. The next `check program` puts every chapter and sound where the edit says.

### new:repairs-without-audio
With `decoded_frames` lowered to 1, applying a program edit that affects an unresolved issue MUST still fail until the issue is linked, and succeed once it is. This covers issues reported on a raw recording, on a scene edit and on a layered mix.

### new:save-before-recording
An order, a `gap_ms` and placements with `at_ms` MUST be saved even if some active scenes are drafts or have no recording. An override that is timed to such a scene fails with `RECORDING_CHECK_FAILED` and names the scene. Those overrides are its `gap_before_ms`, an overlap on either side and a placement with that `chapter`. `check program` and `render program` still need every scene to be recorded.

### new:automatic-pins
When a program edit is saved, Cue MUST pin each scene that has a timed override and no pin yet to its current performance. If the same script also edits that scene, the pin is for the edited performance. `Program.edit()` and `Program.at()` return the saved pins.

### new:stale-pins
When the performance of a pinned scene with a timed override has changed, `check program`, `render program` and saving a program edit MUST fail with `INVALID_PROGRAM_PLAN` and name the scene. The hint says to check the timing and then remove the scene from `dry_pins`, and saving the edit without that pin accepts the current performance.

### new:pin-scope
A scene edit MUST make the scene's pin stale, even if it only changes the gain. Sounds placed in the scene and envelopes from `set_envelopes` don't. A pin for a scene without a timed override has no effect.

### new:preview-checks-the-edit
A preview MUST refuse a program edit with the same `error.code` and `error.subject` that applying it would return for its order, pins, overlaps, placements or missing recordings.

### new:overload-found-by-check
An edit whose mix goes over full scale MUST be saved. `check program` and `render program` then return `MIX_OVERLOAD`, and the earlier edit can still be read with `Program.at()` and saved again.

### new:long-render-hint
When `Program.render()` or `Program.master()` in a script runs out of `decoded_frames` or `scratch_bytes`, the hint MUST say that the edit can be applied without rendering it in the script, and name `cue check program` and `cue render program` for the whole program.

## Modified

### CUE-131
Pin each timed override to the performance it was made for. Include each active scene exactly once. Reject retired, duplicate or omitted chapters, stale bindings and impossible transitions. Flag overrides orphaned by retirement and offer remapping. Committed changes MUST invalidate only dependent assembly reviews. Unrelated recording and scene selections MUST survive. Resolve program anchors after gap changes. Direct assembly changes MUST check all affected repairs, including timing moves across chapters, before committing.

### CUE-343
When a gap, an overlap, the order or the length of a chapter changes, a placement anchored to a finish MUST keep its offset from that chapter's end. If the chapter's own performance changed, its stale pin has to be removed first, as for a placement anchored to a start.

### CUE-348
The same help MUST say that Cue pins timed overrides when the edit is saved, and how to accept a changed performance by removing its scene from `dry_pins`. Its example and `cue help assemble` don't look up or set a pin.

## Removed

## Removed decisions

- assembly-direction: `dry_pins` maps bare scene IDs to the current chapter `dry_digest`. Pin a per-chapter gap's incoming scene, both transition endpoints, and the chapter of a relative placement. Invalid roster entries, missing or stale pins, and invalid joins use `INVALID_PROGRAM_PLAN` with the affected chapter as subject.

## Decisions

- @spec(new:save-without-audio) Raising `decoded_frames` is not the fix. The work would still grow with the program, and any fixed limit can be passed.
- @spec(new:save-without-audio) Saving still reads the retained files to compare their digests, so a missing or damaged recording is refused as before.
- @spec(new:automatic-pins) A pin is the digest of the recording for a raw take, of the edit WAV for an edited scene, and of the inputs that shape the dialogue timeline for a layered scene. The catalog has all three, while `dry_digest` needs the audio decoded.
- @spec(new:automatic-pins) Scripts don't have to supply pins. The documented example computed the current digest and set it in the same script, so the pin only proved that the script had run.
- @spec(CUE-131) Invalid roster entries, stale pins and invalid joins still use `INVALID_PROGRAM_PLAN` with the affected chapter as subject.
- @spec(new:stale-pins) A pin saved with an unedited recording's `dry_digest` is stale after this change, and is replaced by removing it. Cue doesn't convert old pins.
- @spec(new:save-before-recording) A scene without a recording counts as having no length when Cue works out which issues an edit moves.
- @spec(new:preview-checks-the-edit) A preview doesn't check issue links or authority. Showing the links that an edit needs is part of #74.

## Notes

From issue #72. Its limit was reproduced on `main` at 70e172b with 50-second synthetic takes at 44.1 kHz. A gap-only edit was saved with 7 scenes and refused with 8.

The 27-scene case has a second cause. Its later scenes weren't recorded yet, and in a small project with 2 of 4 scenes recorded, a new order passes the preview and then fails on apply with `RECORDING_CHECK_FAILED`. Without `save-before-recording`, that production would still have been stopped.

`StageProgramRepair` in `project/program_repair.go` does the decoding, once for the new program and once for the saved one. It needs four things, and the catalog has them all.

| Needed | Source without audio |
|---|---|
| Length of a chapter | Frames of the take, edit or layered mix, extended by resolved scene placements |
| Which source audio plays where, for issue windows | Spans stored with the edit or layered mix, or one span for a raw take |
| Pins | Digest of the take or edit, or layered dialogue inputs |
| Place of each program sound | `resolveProgramPlacements`, which already reads only the catalog |

A prototype replaced the audio walk with these facts. With `decoded_frames` at 1, a 14-scene edit with an opening rest, a changed gap and three placements was saved in 0.1 seconds. `check program` then put the chapters and sounds on the expected frames. Of 1,892 eval cases, 11 failed, in `Test_CUE_131_RejectsInvalidRosterPinsAndTransitionsAtomically`, `Test_CUE_157_WarmCandidatesMatchBypassWithDuckingAndStereoTransitions` and `Test_CUE_343_FinishFollowsGapOverlapOrderAndRepinnedDryLength`. All three supply pins in the old form, or expect an edit without a pin to be refused, so their fixtures have to change. CUE-157 itself doesn't change and its eval has to keep the same coverage. Running the same validation in previews made no other eval fail. A second run set the remaining decode budget to 0 just before the save. The evals for program edits and issue repairs gave the same result, including `Test_CUE_131_GapChangeChecksIssuesInEachAffectedChapter`. That run covered no program edit that moves an issue on a layered mix, so `repairs-without-audio` needs an eval for it.

Sounds placed in a scene can come from the same recording as its dialogue. The prototype left them out of the spans, so an issue on such a recording needs an eval that compares the result with today's.

Program comparisons with `run --propose` and auditions of a program inside a script still render it and keep their limits. For a long program, the way to hear a change is to apply it, render it, listen, and go back with `Program.at()` if needed.
