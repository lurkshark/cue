---
module: cue
---

## Motivation

The director can accidentally supply two readings for one line or conflicting answers in one brief command. Saving only the last value silently loses creative intent, especially when the saved scene cannot be replaced.

## Interface

Use cue.Run to supply a brief or scene before recording. Scene field names are lowercase and case-sensitive. The same field may occur in different objects.

## Added

### new:unambiguous-scene
Repeated JSON keys within a scene, voice or cue object, including equivalent escaped names, or incorrectly cased keys MUST return nonzero with error.code INVALID_SCENE. Preserve next and allow a corrected scene with repeated fields across separate cues.

### new:unambiguous-brief
Repeating a flag within a brief command MUST fail with nonzero exit and error.code INVALID_BRIEF, preserving the previous answers, revision and next. Updating a saved answer in a later command remains valid.

## Modified

## Removed

## Decisions
