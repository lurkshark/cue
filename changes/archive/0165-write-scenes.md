---
audit_rounds: 1
module: cue
phase: applied
run: 20270101T000856-5c08f5b181c42c14edb0d66d
---

## Motivation

The director writes the whole script in Cue. Agents did this with JSON documents and one command per scene, and asked for a readable screenplay form (#50) and a way to insert a scene in order (#85).

A writer can correct a story after drafting scenes from it. Each scene needs to keep the passage it cited until the writer chooses to update that citation.

## Interface

- `project.source(id).set_text(text)`, `source.revision`, `scene.source` and `scene.set_source(source)`.
- `project.add_voice(id, name, direction=, character=)`, and on a voice `set_name`, `set_direction`, `set_character` and `set_provider_voice`.
- `project.add_scene(id, title, source, after=)`, and on a scene `set_title`, `set_beat`, `set_location`, `set_notes`, `retire(reason)` and `restore(reason)`.
- `scene.say(voice, text, id, direction=)`, `effect`, `ambience`, `music` and `pause`. All take `before=` or `after=` with a cue. Cues have `set_text`, `set_direction`, `move` and `remove`.
- `scene.effect(name, description=, id=, duration_ms=, at_ms=)`. `ambience` and `music` take the same arguments, and `scene.pause(ms, id=)` a length.
- `scene.line(id)`, `scene.cue(id)`, `scene.location` with `name` and `exterior`, and `scene.status`.
- `scene.script.text`, `scene.set_script(text)` and `project.set_script(text)`.

A script text looks like this. The length and `at` are optional where the operation doesn't require them. A `scene` line starts a scene and is only allowed in `project.set_script`.

```text
[scene 01] Sorting Office
@iris #iris-01 (warm)
Dad had a particular way of ringing the bell.

[effect bell #signal 1200ms] Two quick strikes, a pause, then one.
[ambience rain #rain 12000ms at 500ms] Rain on a tin roof.
[pause 800ms #wait]
```

## Added

### CUE-422
A voice MUST need only a name and a direction. Character notes and a provider voice ID are optional and independent of each other. A narrator is an ordinary voice.

### CUE-423
Changing a voice MUST keep its ID and leave other voices as they are. An empty name or direction fails. Setting a field to the value it has stages nothing.

### CUE-424
`project.add_scene` MUST append a draft that cites an existing source, or put it after the scene named by `after`. Other scenes keep their order, recordings and edits. `project.scenes` lists active scenes in playback order, and there is no second order anywhere.

### CUE-425
A scene MUST be ready when it has a title, a source, a beat and at least one spoken line, and every line has a direction of its own or a voice with one. Otherwise it is a draft, and `scene.blockers` names each thing that is missing.

### CUE-426
Effects, ambience and music MUST have a description, and pauses a positive duration. Effects without a duration count as 1,000 ms, while ambience and music need one. Any of them may have a start time, and none becomes speech. An invalid value fails and names the cue.

### CUE-427
Retiring a scene MUST take it out of active work and keep its ID, script, recordings, history and place. Restoring puts it back there. Retiring twice, restoring an active scene or reusing a retired ID fails.

### CUE-428
The impact of a change MUST name the changed fields and the affected scenes, and nothing else. Each later kind of impact follows the same rule.

### CUE-429
One script MUST be able to add a source, voices and an ordered scene with dialogue, directions, sounds and pauses. A new process then reads back exactly those values.

### CUE-430
An unknown voice, a duplicate cue ID, an invalid duration or a cue that `before` or `after` doesn't find MUST fail the whole run and name the cue.

### CUE-431
`scene.script.text` MUST return the scene's cues in the script format, including staged edits. Passing it back to `set_script` stages nothing.

### CUE-432
`scene.set_script(text)` MUST replace the scene's cues. A cue whose ID stays keeps its identity, recordings and anchors when only its words change. A cue without an ID gets one, which `script.text` then shows.

### CUE-433
An unknown voice, a malformed line, a duplicate ID or an invalid duration in a script text MUST fail with the line number and the offending text, and stage nothing. Every bad line is reported at once.

### CUE-434
`project.set_script(text)` MUST accept several scenes in one text. It adds the new ones in the order given and updates the others. Scenes that the text doesn't mention stay as they are. A new scene uses the project's only source. If there are several, it stays a draft until `set_source`.

### CUE-435
A saved change to one scene MUST stay applicable after another scene, voice or source is added or edited. A change whose script looped over `project.scenes` is refused with `STALE_CHANGE` after a scene is added or retired. Calling `project.impact()` doesn't count as reading the project.

### CUE-436
`project.source(id).set_text(text)` MUST stage a new revision of that source under the same ID and in the same collection position. The working source shows the new text immediately and the base keeps the committed text. Applying preserves the exact Unicode and line endings across restarts. Empty text fails, identical text stages nothing, and `add_source` with different text under an existing ID still fails with `SOURCE_EXISTS`.

### CUE-437
A scene MUST cite the source revision chosen when it was created or last given a source. After a source edit, `scene.source.revision` and `scene.source.text` still return the cited revision and its exact text, including after retirement, restoration and a restart. New scenes given the current source cite its latest revision. Calling `scene.set_source(project.source(id))` updates only that scene's citation and leaves its script unchanged.

### CUE-438
Applying a saved change that read or edited the current version of a source MUST fail with `STALE_CHANGE` and name that source if a newer revision has been committed. Reading only an earlier revision through a scene's pinned citation does not depend on the latest revision.

## Modified

## Removed

## Decisions

- In screenplay output, sound descriptions with no ending punctuation are displayed as sentences. Setting the generated screenplay back on the same cue preserves the original description, including its exact punctuation.
- Cue IDs assigned by the screenplay parser use the next available `cue-N` in that scene. The parser reserves the IDs already in the scene and any explicit IDs in the replacement text.

## Notes

- Offline fail-first on `467c8a6` compiled the eval binary and reported 21 failing top-level CLI cases, with a failure for every ID from CUE-422 through CUE-438. The targeted command was `CGO_ENABLED=0 go test -json ./packages/cue/evals -run '^Test_CUE_(42[2-9]|43[0-8]|388_SceneLoop|393_OtherScene|401_DefaultScene|405_SceneAndScene|420_StrategyChange)' -count=1` with `OPENROUTER_API_KEY` and `FAL_KEY` unset.
- Eleven cases skipped on the baseline. Five earlier cases will run once scene authoring is exposed and cover iteration snapshots, independent scene commits, omission of full script text from default results, scene summaries, and strategy revalidation of active scripts.
- These six cases use public help to detect their prerequisites. Each spec also has an active eval in this change.

  | Eval | Prerequisite |
  | --- | --- |
  | `Test_CUE_424_InsertingSceneKeepsOtherSceneRecording` | `takes-and-sounds` supplies take import and selection. |
  | `Test_CUE_424_InsertingSceneKeepsOtherSceneEdit` | `edit-performances` supplies the edit and its history using a take from `takes-and-sounds`. |
  | `Test_CUE_427_RetiringSceneKeepsItsRecording` | `takes-and-sounds` supplies retained and selected takes. |
  | `Test_CUE_427_RetiringSceneKeepsEarlierHistory` | `policy-and-decisions` supplies the general scene history query. |
  | `Test_CUE_432_ReplacingOnlyWordsKeepsSelectedTake` | `takes-and-sounds` supplies the selected take and the script recorded with it. |
  | `Test_CUE_432_ReplacingOnlyWordsKeepsLinePlacementAnchor` | `place-sounds` supplies placement anchors using a take from `takes-and-sounds` and its confirmed mark from `find-passages`. |

- CUE-429 reads both voice names and directions and the scene citation in new processes. CUE-435 now exercises a committed edit to another source through `set_text`. The source tests check that exact text from three revisions survives restarts, that scene citations retain their history through retirement and restoration, and that stale applies name the current source they used.
- Public voice creation requires a direction. The readiness eval checks both inherited and local direction through public authoring.
- The existing Go facade exposes the CLI used by these evals. The disposable `packages/cue/internal/scripthost` and `packages/cue/internal/command` trees can supply authoring bindings, help and diagnostics. Source history, scene and voice storage, playback order, impact, script parsing and stale checks can live in `packages/cue/internal/project`.
- The offline targeted eval run passed 26 top-level cases, including all five earlier evals gated on scene authoring. The six evals gated on later changes still skipped.

## Provenance

- evals 2027-01-01T00:15:26.911455519Z agent=codex-gpt-6-2-sol-high delivery=host fireweed=0.3.2 playbook=8166530e0229b7590dd653f9fa89410297de4d1dc86a99a4be123a7c6c8208a6 tests=296 failing=33 passing=245
- audit 2027-01-01T00:16:05.847259688Z agent=codex-gpt-6-3-astra-high delivery=host fireweed=0.3.2 playbook=d07165ee60a1dfc33c7fb7539847425d0d782bf03907a858ad0efd72bb5ac5e3 tests=0 failing=0 passing=0
- evals 2027-01-01T00:17:49.148092939Z agent=codex-gpt-6-2-sol-high delivery=host fireweed=0.3.2 playbook=8166530e0229b7590dd653f9fa89410297de4d1dc86a99a4be123a7c6c8208a6 tests=296 failing=33 passing=245
- audit 2027-01-01T00:18:12.366633226Z agent=codex-gpt-6-3-astra-high delivery=host fireweed=0.3.2 playbook=d07165ee60a1dfc33c7fb7539847425d0d782bf03907a858ad0efd72bb5ac5e3 tests=0 failing=0 passing=0
- impl 2027-01-01T00:31:21.40091529Z agent=codex-gpt-6-2-sol-high delivery=host fireweed=0.3.2 playbook=207a5c2f00b27912675d61410b96197c1266336521f13d85cf071b47c901ffad tests=330 failing=0 passing=317

## Audit

No findings; checked CUE-422, CUE-423, CUE-424, CUE-425, CUE-426, CUE-427, CUE-428, CUE-429, CUE-430, CUE-431, CUE-432, CUE-433, CUE-434, CUE-435, CUE-436, CUE-437, CUE-438
