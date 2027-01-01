---
module: cue
fixes:
  - CUE-636
  - CUE-640
  - CUE-641
---

## Motivation

A producer has chosen a saved change, but the next session asks for the same decision again. Repeating it fails as stale. The director cannot tell from the task list that the change can already be applied.

## Interface

Use outstanding requirements when ranking waiting changes in `cue next` and `project.status()`. Evaluate the producer's choice under the current policy, including a qualifying `revise`, as `cue apply` does. Keep any remaining generation permissions visible. Preserve the original preview and decision history.

Once the choice is satisfied, stop asking for it and counting it as outstanding. For that change's own scope, point to applying it with a reason if it is ready. A choice for a different change must never clear this one.

## Added

## Modified

## Removed

## Decisions

## Notes

At `395386e`, select a take, switch to consultative and preview a rename of its speaking voice. Follow `cue next CHANGE` to report `choose` with a reason. Both `cue next CHANGE` and `cue next scene:01` still suggest the same choice with the same revision. Replaying it gives `STALE_DECISION`, while direct `cue apply CHANGE --reason TEXT` succeeds.

Check the pending list, task priority and `open` across processes before and after the decision. Also exercise a policy change that introduces a new choice requirement after the preview, and a change with both a producer choice and a reference permission.
