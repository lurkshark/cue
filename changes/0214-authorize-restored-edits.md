---
module: cue
fixes:
  - CUE-514
---

## Motivation

Under the consultative policy the producer decides about changes to recorded scenes. Restoring a retired scene and rewriting it in one change avoids that decision. The same rewrite as a second change, after the restore is applied, asks for it.

## Interface

Restoring a scene needs no choice. Any other edit of that scene in the same change needs the choice it would need if the scene were already active.

## Added

## Modified

## Removed

## Decisions

## Notes

Reproduced at `395386e`. `s.restore(reason=...)` followed by `s.line("a").set_text(...)` in one script gives an empty `needs` and applies, while the same line edit of the active scene lists the producer's choice.

`packages/cue/internal/project/editorial_scope.go` skips a scene whose committed version is retired, so later edits in the same change list nothing in `needs`.

Under the consultative policy, retire a scene with a selected take. Then restore it and change a line in one script, and repeat that with an edit, a placement, a selected take, a reading and a change of its voice. Each change needs the producer's choice. As controls, restoring alone needs none, and neither does restoring and editing a scene without a selected take.
