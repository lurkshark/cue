---
module: cue
fixes:
  - CUE-529
  - CUE-561
---

## Motivation

A producer reports that a passage in the finished program is too loud, and the repair is checked and closed. Later someone changes the same passage again. Cue keeps the issue closed and lets the program be published without anyone listening to that passage again.

## Interface

An issue reported on the program follows the same rule as one reported on a scene. When its audio changes after it was closed, it asks for a new check and gives the range on the program's clock. Until then the program can't be published, and `cue next` leads to the check.

This covers every way of changing what the program plays there, including scene edits, gaps, overlaps, program sounds, order and delivery settings. An issue whose passage only moves stays closed.

## Added

## Modified

## Removed

## Decisions

## Notes

`checkProgramIssues` in `packages/cue/internal/project/script_program_store.go` skips every issue that has been verified.

File an issue on a program range, choose `edit`, apply the repair, verify it with a pass, and then change the same passage again through each of the routes above. Then try `project.publish`. As controls, change a passage elsewhere, and insert a scene earlier so that the passage only moves.
