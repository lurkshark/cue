---
module: cue
---

## Motivation

A fresh director should be able to write a whole scene from source with no intermediate JSON plumbing.

## Interface

cue run with project.set_strategy, project.source, project.add_voice, project.add_scene, scene.set_location, scene.say, scene.effect and scene.pause as in design section 5. Also support filling an existing empty opening draft.

Use the retained cue.Run or cue.RunWith boundary. See cue-design.md §§ 4, 6, 8, 11.

## Added

### new:script-authoring-compose
Create a narrator and character, an ordered scene citing a source, location metadata, dialogue with directions, sound cues and pauses in a single invocation. scene.script.summary() MUST reflect staged order, roles and draft blockers. Commands MUST see exactly the applied values after restart. Expose project.retire_scene(id, reason) and project.restore_scene(id, reason) with the same membership rules. project.scenes reflects staged active order. Explicit lookup still finds retired scenes.

### new:script-authoring-safe-authoring
A bad cross-reference, duplicate cue or invalid duration MUST roll back the entire batch. Preview MUST show additions and preserve the existing brief and unrelated scenes. Changing strategy requires revalidation and reports incompatible direction without losing the canonical script.

## Modified

## Removed

## Decisions
