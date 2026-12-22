---
module: cue
---

## Motivation

Give a new director the ordered script and voice behind one recorded scene, preserving canonical speech separately from performance direction and sound intent (design section 5).

## Interface

Use cue.Run with project resolution as for next. Use one inline JSON argument as data for one scene with one speaker. No editing or generation.

## Added

### new:record-scene
After approach, audience and strategy, `cue scene JSON` MUST save a scene with id, voice (id, name and optional character) and ordered nonempty cues (unique id, either speaker matching the voice and text with optional direction, or sound alone). Values are nonblank strings. Success returns exit 0 with project and new revision. `cue show scene` MUST reopen that version with the exact scene object under scene, preserving the original story separately.

### new:scene-guide
Before scripting, scene-stage next MUST give runnable next_args for scene with an example including speech and sound. After saving and before take import, next MUST return stage take, current project and revision, scene_id, ordered cue_ids and next_args ["import","take","PATH"].

### new:scene-errors
Malformed JSON, duplicate cue IDs, unknown speaker, ambiguous speech plus sound or empty cues MUST fail with nonzero exit and error.code INVALID_SCENE. An incomplete brief MUST yield BRIEF_REQUIRED and a second valid scene SCENE_EXISTS, both nonzero. Failures MUST preserve revision, guidance and any saved scene.

## Modified

## Removed

## Decisions
