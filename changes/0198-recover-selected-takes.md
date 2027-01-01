---
module: cue
fixes:
  - CUE-635
  - CUE-640
---

## Motivation

After a selected recording is damaged, Cue repeatedly asks the director to import a new one. Each import succeeds but leaves the damaged take selected. A director following the instructions can accumulate alternatives without ever reaching a playable scene.

## Interface

Distinguish a missing selection from a selected take whose bytes are unavailable. Identify the affected take and job in `project.status` and lead the director to restore the original or explicitly select a usable alternative. When a new recording is needed, guide the director through selection after import. Preserve the prior take, the choice of replacement and the normal authority checks. A later import alone must never silently switch the selection.

## Added

## Modified

## Removed

## Decisions

## Notes

In an isolated copy with one selected `performance`, damage its stored WAV. At `395386e`, `cue check scene:01` reports `damaged`. Follow `cue next scene:01` with a distinct valid recording and a new take ID and apply the preview. `scene.selected_takes` still names the damaged take, and `cue next` repeats the same `add_take` task.

Exercise missing bytes as well as changed bytes. With an intact alternative already present, follow the guidance to a usable selection without another import. Check the resulting selection and playback in a new process. Retain the ordinary first-import path for a job without a selection.
