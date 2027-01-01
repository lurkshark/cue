---
module: cue
fixes:
  - CUE-393
  - CUE-435
---

## Motivation

A director checks one scene's status before proposing a title for it. Work on a different scene then invalidates the preview even when every fact in the requested status is unchanged. This makes scene-by-scene scripts interfere with one another.

## Interface

An inspection through `project.status(ref="scene:01")` depends on that scene and the relevant facts contributing to its status. An unrelated saved change or commit elsewhere must leave a scene-local preview applicable. Keep normal conflict checks on the scene and on dependencies the script reads explicitly, including membership and order when it asks for `project.changes` or loops over `project.scenes`.

## Added

## Modified

## Removed

## Decisions

## Notes

At `395386e`, use two active scenes and save this preview.

```python
report(project.status(ref="scene:01"))
project.scene("01").set_title("Revised opening")
```

In a second process preview and apply a title edit to scene 02. The value of `project.status(ref="scene:01")` is identical before and after that edit. Applying the first preview fails with `STALE_CHANGE` and `changed` containing only `changes`. Reading `project.scene("01").status` instead allows the same edit.

Check that both titles survive in either commit order. Include a conflicting edit to scene 01 and an explicit collection read as controls. Keep the exceptions for heard reports, notes and spending.
