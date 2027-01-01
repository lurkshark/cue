---
module: cue
phase: applied
run: 20270101T031038-4a4b5dccd819995ab11fba4d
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

### CUE-482
`scene.set_edit` MUST accept audio that is made from the scene's own selected take, sounds in the project and silence. Reads later in the script see its new length and impact. A value that was taken from `scene.edit.audio` before doesn't change.

### CUE-483
Applying an edit MUST store how it was made, keep the take unchanged and give a new process the same samples. If the take's file is missing or changed, the change can't be applied.

### CUE-484
Audio of an earlier edit MUST stay playable and unchanged after newer edits, also when a comparison, an issue or a decision refers to it.

### CUE-485
Setting an earlier edit again MUST make a new edit with the same audio, and leave the history as it was. `scene.edit.history()` gives each edit's revision, reason and whether it is current.

### CUE-486
An edit's audio MUST map each range to the source ranges it came from, including both sides of a crossfade, and mark inserted silence.

### CUE-487
`cue check scene:ID` MUST report an edit's length, peak, loud cuts and overloads, and exit nonzero when it overloads.

### CUE-488
Listening coverage of an edited scene MUST carry over to a later edit exactly where the audio is unchanged, including where it moved. New joins and changed audio need another listen.

### CUE-489
Selecting another take MUST leave an edit that was made from the old one unused, and list it in the impact. The scene then plays the new take until the edit is set again.

### CUE-490
`cue render scene:ID` MUST store the finished scene as audio and return its ID, length, digest and peak. The same scene gives the same render. A scene without a usable recording, or one that overloads, fails with the reason and stores nothing.

## Modified

## Removed

## Decisions

- When edited audio splits, shortens or repeats a line's source range, keep it as one occurrence and report each surviving part on the edited audio's clock.

- In edited or assembled audio, use a confirmed line's mapped position only if the whole line survives. A partly removed line needs new offsets.

- A staged performance edit lists `edit` in `project.impact().changed_fields` and the scene in `affected_scenes`. When a take selection leaves an edit unused, `unused_edits` lists its `scene` and `revision`.

- `scene.edit.audio.time_map.spans` uses half-open result and source frame ranges. Source spans identify their take or sound in `source`, overlap spans give both contributors, and a `gap` span marks inserted silence.

- An occurrence returned by `review.term` lists its surviving ranges in `parts`, in edited order and with `start_ms` and `end_ms` on the edit's clock.

- `cue check` reports edit `frames`, `duration_ms`, `peak`, `overloads` and `warnings` beside the existing recording-job results. Warnings identify a cut by `cut_frame`. A new crossfade needs listening across its whole overlap, including its endpoints.

- `@builtin/review-joins` returns one labeled excerpt per join in edit order. A scene edit with no joins produces no excerpts.

- `cue render` returns `ref`, `digest`, `frames`, `duration_ms` and `peak`. `cue listen` accepts the returned `render:` reference after later edits and across process restarts.

## Notes

The offline public command evals produced fail-first results for CUE-482 through CUE-490. The CUE-018 and CUE-383 help-list evals passed with the new render route probe on the baseline. The earlier `Test_CUE_424_InsertingSceneKeepsOtherSceneEdit` and `Test_CUE_463_RenderDoesNotAddAHeardReport` gates become due with this change.

`Test_CUE_484_IssueCanStillPlayAnEarlierEditItCites` waits for `issues`. `Test_CUE_484_DecisionKeepsAnEarlierEditPreviewPlayable` waits for `policy-and-decisions` and uses a producer decision on a saved change with the exact audio preview. `Test_CUE_490_FinishedSceneIncludesPlacementsAndEditPlaybackIsDry` waits for `place-sounds`. Active evals already cover historical edit and comparison playback, retained render playback and failed renders.

The public Go facade already accepts argv. The implementation can extend command routing and help under `internal/command`, edit members and review operations under `internal/scripthost`, and durable edit staging, selection impact, apply, playback coverage, checks and renders under `internal/project`. The evals need no temporary behavior in the facade.
## Provenance

- evals 2027-01-01T03:19:27.511883672Z agent=codex-gpt-6-2-sol-high delivery=host fireweed=0.3.2 playbook=8166530e0229b7590dd653f9fa89410297de4d1dc86a99a4be123a7c6c8208a6 tests=517 failing=19 passing=481
- audit 2027-01-01T03:19:54.008715651Z agent=codex-gpt-6-3-astra-high delivery=host fireweed=0.3.2 playbook=d07165ee60a1dfc33c7fb7539847425d0d782bf03907a858ad0efd72bb5ac5e3 tests=0 failing=0 passing=0
- impl 2027-01-01T03:34:39.554380326Z agent=codex-gpt-6-2-sol-high delivery=host fireweed=0.3.2 playbook=207a5c2f00b27912675d61410b96197c1266336521f13d85cf071b47c901ffad tests=518 failing=0 passing=503

## Audit

No findings; checked CUE-482, CUE-483, CUE-484, CUE-485, CUE-486, CUE-487, CUE-488, CUE-489, CUE-490
