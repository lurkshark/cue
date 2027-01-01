---
module: cue
fixes:
  - CUE-637
  - CUE-640
---

## Motivation

A director returning to a revised script sees the old recording labeled current. Cue even labels a scene render current after that scene has been retired. The last playable audio is useful, but the director needs to know which version it represents.

## Interface

Compare an individual scene render with its scene in the requested view. A subsequent dialogue change or retirement makes the retained result out of date and identifies the scene in `changed_scenes`, even when the selected audio bytes are unchanged. Keep the old audio playable. Skip retired scenes as work items.

Show the change in working `project.status()` during the preview and in `cue next` after applying. Leave `project.base` at the committed view. An unrelated scene edit alone must not invalidate a scene-scoped result.

## Added

## Modified

## Removed

## Decisions

## Notes

At `395386e`, import a take, render the program and then `cue render scene:01` so the individual render is newest. Change the words of an existing line without changing the selected take. The staged production status and the subsequent project and scene `next` responses all show `current: true` without `changed_scenes`. Retire scene 01 and the project response still shows the same render as current.

Test the returned playback arguments in another process. Include a fresh scene render after revision and an unchanged program render as controls.
