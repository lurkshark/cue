---
fixes:
    - CUE-391
    - CUE-392
    - CUE-512
module: cue
phase: applied
run: 20270102T000226-b69ebd2d43a673f02a372708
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

The focused evals reproduced the failures on `868ac98` with `CGO_ENABLED=0`. `Test_CUE_391_ReturningToActiveEditKeepsOnlyFrozenAlternative` saved an extra unlabeled change even though the frozen quieter alternative applied and played as expected. `Test_CUE_392_IdenticalPerformanceRecipeSavesNothing` saved a change both after rebuilding the original clip and after assigning the active edit directly. The direct assignment under consultative policy also listed a producer choice. `Test_CUE_512_ApplyingAnIndependentTitleEditPreservesTheSceneApproval` listed a scene edit in the impact, added an edit-history entry and made the scene approval stale after applying the title change. The program audio digest stayed the same.

The same-sample edit at different source times, the same recipe on a different selected take, and the existing restoration of a different historical edit all passed. The focused previews and applies checked for zero decoded frames. `packages/cue/internal/project/script_edits.go` and `packages/cue/internal/project/change_run.go` remain writable for implementation.

The focused evals passed after implementation, including the frozen alternative, the unchanged recipe, the independent title change, both distinct-edit cases, and historical restoration. A temporary command-boundary check also passed for equivalent recipes built with shared or separate inputs and for different sound references that point to identical bytes.

`CGO_ENABLED=0 fireweed verify --quick` passed with provider credentials unset. Fireweed reported case-count warnings for other specs.

## Provenance

- evals 2027-01-02T00:08:15.583699387Z agent=codex-gpt-6-2-sol-high delivery=host fireweed=0.3.2 playbook=8166530e0229b7590dd653f9fa89410297de4d1dc86a99a4be123a7c6c8208a6 tests=1213 failing=5 passing=1208
- audit 2027-01-02T00:09:05.014734255Z agent=codex-gpt-6-3-astra-high delivery=host fireweed=0.3.2 playbook=d07165ee60a1dfc33c7fb7539847425d0d782bf03907a858ad0efd72bb5ac5e3 tests=0 failing=0 passing=0
- impl 2027-01-02T00:15:06.356049715Z agent=codex-gpt-6-2-sol-high delivery=host fireweed=0.3.2 playbook=207a5c2f00b27912675d61410b96197c1266336521f13d85cf071b47c901ffad tests=1213 failing=0 passing=1213

## Audit

No findings; checked CUE-391, CUE-392, CUE-512
