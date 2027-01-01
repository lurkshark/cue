---
module: cue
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

### new:was-cue-010
A voice MUST need only a name and a direction. Character notes and a provider voice ID are optional and independent of each other. A narrator is an ordinary voice.

### new:was-cue-011
Changing a voice MUST keep its ID and leave other voices as they are. An empty name or direction fails. Setting a field to the value it has stages nothing.

### new:was-cue-012
`project.add_scene` MUST append a draft that cites an existing source, or put it after the scene named by `after`. Other scenes keep their order, recordings and edits. `project.scenes` lists active scenes in playback order, and there is no second order anywhere.

### new:was-cue-013
A scene MUST be ready when it has a title, a source, a beat and at least one spoken line, and every line has a direction of its own or a voice with one. Otherwise it is a draft, and `scene.blockers` names each thing that is missing.

### new:was-cue-014
Effects, ambience and music MUST have a description, and pauses a positive duration. Effects without a duration count as 1,000 ms, while ambience and music need one. Any of them may have a start time, and none becomes speech. An invalid value fails and names the cue.

### new:was-cue-015
Retiring a scene MUST take it out of active work and keep its ID, script, recordings, history and place. Restoring puts it back there. Retiring twice, restoring an active scene or reusing a retired ID fails.

### new:was-cue-057
The impact of a change MUST name the changed fields and the affected scenes, and nothing else. Each later kind of impact follows the same rule.

### new:was-cue-079
One script MUST be able to add a source, voices and an ordered scene with dialogue, directions, sounds and pauses. A new process then reads back exactly those values.

### new:was-cue-080
An unknown voice, a duplicate cue ID, an invalid duration or a cue that `before` or `after` doesn't find MUST fail the whole run and name the cue.

### new:was-cue-264
`scene.script.text` MUST return the scene's cues in the script format, including staged edits. Passing it back to `set_script` stages nothing.

### new:was-cue-265
`scene.set_script(text)` MUST replace the scene's cues. A cue whose ID stays keeps its identity, recordings and anchors when only its words change. A cue without an ID gets one, which `script.text` then shows.

### new:was-cue-266
An unknown voice, a malformed line, a duplicate ID or an invalid duration in a script text MUST fail with the line number and the offending text, and stage nothing. Every bad line is reported at once.

### new:screenplay
`project.set_script(text)` MUST accept several scenes in one text. It adds the new ones in the order given and updates the others. Scenes that the text doesn't mention stay as they are. A new scene uses the project's only source. If there are several, it stays a draft until `set_source`.

### new:unrelated-work
A saved change to one scene MUST stay applicable after another scene, voice or source is added or edited. A change whose script looped over `project.scenes` is refused with `STALE_CHANGE` after a scene is added or retired. Calling `project.impact()` doesn't count as reading the project.

### new:edit-source
`project.source(id).set_text(text)` MUST stage a new revision of that source under the same ID and in the same collection position. The working source shows the new text immediately and the base keeps the committed text. Applying preserves the exact Unicode and line endings across restarts. Empty text fails, identical text stages nothing, and `add_source` with different text under an existing ID still fails with `SOURCE_EXISTS`.

### new:pinned-source-citation
A scene MUST cite the source revision chosen when it was created or last given a source. After a source edit, `scene.source.revision` and `scene.source.text` still return the cited revision and its exact text, including after retirement, restoration and a restart. New scenes given the current source cite its latest revision. Calling `scene.set_source(project.source(id))` updates only that scene's citation and leaves its script unchanged.

### new:source-conflicts
Applying a saved change that read or edited the current version of a source MUST fail with `STALE_CHANGE` and name that source if a newer revision has been committed. Reading only an earlier revision through a scene's pinned citation does not depend on the latest revision.

## Modified

## Removed

## Decisions

## Notes
