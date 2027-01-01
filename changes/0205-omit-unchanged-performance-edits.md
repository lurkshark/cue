---
module: cue
fixes:
  - CUE-391
  - CUE-392
  - CUE-512
---

## Motivation

A director compares a quieter cut with the approved one, then returns to the active edit. Cue saves an extra, unlabeled change for the approved version. Applying it creates another history entry and invalidates the approval, although the selected take and the edit are exactly as they were.

## Interface

When the final performance edit uses the same selected take and the exact same edit recipe as the active edit at the start of the run, omit that edit from the change and impact. Keep independent edits and frozen alternatives. If nothing else changed, require no producer choice and save no additional change.

Restoring a different historical edit still creates a new history entry. Equal duration or equal rendered samples alone cannot establish that two recipes have the same sources, timing and edit map.

## Added

## Modified

## Removed

## Decisions

## Notes

At `395386e`, import a 1,500 ms performance, commit a 1,200 ms clip as the active edit and approve the scene and its prerequisites. Run this comparison.

```python
s = project.scene("01")
original = s.edit.audio
s.set_edit(original.gain(-2))
project.candidate("Quieter")
s.set_edit(original)
```

Cue saves both `Quieter` and an unlabeled change. Omitting the candidate still saves the latter. Applying the round trip in delegated mode advances the revision, grows the edit history from one to two, and flips `scene.stale` to true. The before and after program digests match. In consultative mode even `s.set_edit(s.edit.audio)` asks for a producer choice.

Verify that the named alternative remains independently applicable and audible. Check a round trip with an unrelated title edit and the existing restoration of a previous, different cut. Keep saving and applying edits free of audio decoding.
