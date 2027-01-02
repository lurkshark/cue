---
bases:
    CUE-499: cba46cd1
module: cue
phase: applied
run: 20270102T014930-a2d02984b81e9737b58f8c09
---

## Motivation

A cut can click or swallow a syllable even when the audio on both sides of it is unchanged. Cue already asks for another listen at a new cut in the edit, and the scene mix that contains the same cut is reported as fully heard.

## Interface

Coverage of a scene's mix and of the program treats a new join in the dialogue as the edit's coverage does (CUE-488). `cue next` and `project.status()` return the short range around the join. Everything else that was heard stays heard.

## Added

## Modified

### CUE-499
Listening coverage of a scene's mix MUST carry over to a later version exactly where the audio is unchanged, including where it moved. A changed level, sound or gap needs another listen only where it can be heard. A new join in the dialogue needs one too, even if the audio on both sides is unchanged. A report on a preview doesn't count for the applied scene.

## Removed

## Decisions

## Notes

The producer decided this after the review of `395386e`.

`mapSignals` in `packages/cue/internal/project/script_mix_coverage.go` builds the mix's map from the dialogue without its joins. Use the range that the edit's coverage already uses for a join, moved to the scene's clock. A join that an earlier heard report covered stays heard after it moves.

Report a scene's mix as heard, cut 200 ms from a quiet passage without a fade, and check that exactly the range around the cut is left for the scene and for the program. Removing the cut again leaves nothing to hear. Cover a track with its own edit (CUE-508).

The offline CUE-499 eval failed first. The existing implementation reports all 35,520 scene frames and all 54,720 program frames as heard after the cut, and `cue next scene:07` suggests rendering. The eval expects the two frames around the join at 340 ms in the scene and 740 ms in the program, with a 339–341 ms listen from `cue next`. The fixture also verifies undo and preservation of a heard join after it moves.

The join mapping and the sample comparison fallback can be changed in `packages/cue/internal/project/script_mix_coverage.go` and `packages/cue/internal/project/script_program_coverage.go`. The existing join mapping is in `packages/cue/internal/project/edit_coverage.go`.

Quick implementation verification passed. After preserving join identity through dialogue filters, the CUE-488, CUE-499 and CUE-508 evals passed again. An additional offline check confirmed that a filtered cut in a quiet passage leaves exactly the two join frames to hear.

## Provenance

- evals 2027-01-02T01:56:24.034327419Z agent=codex-gpt-6-2-sol-high delivery=host fireweed=0.3.2 playbook=8166530e0229b7590dd653f9fa89410297de4d1dc86a99a4be123a7c6c8208a6 tests=1246 failing=2 passing=1244
- audit 2027-01-02T01:57:11.257447479Z agent=codex-gpt-6-3-astra-high delivery=host fireweed=0.3.2 playbook=d07165ee60a1dfc33c7fb7539847425d0d782bf03907a858ad0efd72bb5ac5e3 tests=0 failing=0 passing=0
- impl 2027-01-02T02:06:07.850271688Z agent=codex-gpt-6-2-sol-high delivery=host fireweed=0.3.2 playbook=207a5c2f00b27912675d61410b96197c1266336521f13d85cf071b47c901ffad tests=1246 failing=0 passing=1246

## Audit

No findings; checked CUE-499
