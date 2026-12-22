---
module: cue
---

## Motivation

An editor must be able to hear a replacement in context and return to the first performance without repurchasing.

## Interface

cue takes SCENE --select TAKE --base REV --reason TEXT, --restore NAME --from CURRENT_NAME, cue status SCENE.

Use the retained cue.Run or cue.RunWith boundary. See cue-design.md §§ 7–10.

## Added

### new:switch-recording-selection
Cue MUST select a verified take for its own scene and job only, preserving every previous take and recording the reason. Reject stale base, mismatched script or job and incompatible active edits. Recompute current listening state, impacted reviews and next action on reopen.

### new:switch-recording-restore
Before integrated finishing, restore MUST switch the entire saved scene and verified raw selection together between named scripts. Check the current script and selection match --from, and destination recording and attached dependencies still match. Reject missing scripts, conflicting edits or mismatched inputs without altering either name. Switching back reuses audio.

## Modified

## Removed

## Decisions
