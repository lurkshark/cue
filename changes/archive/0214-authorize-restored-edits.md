---
fixes:
    - CUE-514
module: cue
phase: applied
run: 20270102T022456-836d17df3266b3258de2cdcc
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

Fail-first verification at `edcf56c` ran `go test ./packages/cue/evals -run '^Test_CUE_514_' -count=1` with CGO disabled and provider credentials unset. Restoration combined with a script, reading, voice or strategy edit returned empty `needs` on both preview and inspection and applied without a producer choice. The performance edit, mix, placement and take selection already required a choice, and both restoration exemptions passed.

The CUE-514 evals and `fireweed verify --quick` passed with CGO disabled and provider credentials unset. The focused evals cover preview, saved-change inspection, rejection without a choice, apply after a choice, and both restoration exemptions.

## Provenance

- evals 2027-01-02T02:29:04.789378133Z agent=codex-gpt-6-2-sol-high delivery=host fireweed=0.3.2 playbook=8166530e0229b7590dd653f9fa89410297de4d1dc86a99a4be123a7c6c8208a6 tests=1272 failing=5 passing=1267
- audit 2027-01-02T02:29:52.34373654Z agent=codex-gpt-6-3-astra-high delivery=host fireweed=0.3.2 playbook=d07165ee60a1dfc33c7fb7539847425d0d782bf03907a858ad0efd72bb5ac5e3 tests=0 failing=0 passing=0
- impl 2027-01-02T02:34:32.380063841Z agent=codex-gpt-6-2-sol-high delivery=host fireweed=0.3.2 playbook=207a5c2f00b27912675d61410b96197c1266336521f13d85cf071b47c901ffad tests=1272 failing=0 passing=1272

## Audit

No findings; checked CUE-514
