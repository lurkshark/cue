---
bases:
    CUE-354: eb06b3b7
module: cue
phase: applied
run: 20261231T034403-2cb909d408e70852dcc1d861
---

## Motivation

`check SCENE` warns when a take ends too soon for the pause that closes the scene. A scene can also have a music cue near its end. An integrated recording leaves music out, but `check` treats the cue as a sound in the recording. If the music comes after the pause, the warning disappears. If it comes between the last line and the pause, `check` ignores the end that the producer confirmed with `mark`. The missing pause is then found only while finishing the program.

## Interface

## Added

### CUE-380
Music cues MUST NOT affect `final_pause`, wherever they are in the scene. The report is the same as for the scene without them. Pauses with only music between them count as pauses in a row, and a line followed only by music and pauses is still the last sound in the scene.

## Modified

### CUE-354
For a usable selected take, `check SCENE` MUST compare the pause that ends the scene with the sound left after the last audible event in the take. A scene ends in a pause if no dialogue, effect or ambience cue follows its last pause. Pauses in a row are added together, and `cue` names the first. Layered scenes, other scenes, and missing or damaged takes have no `final_pause`.

## Removed

## Decisions

- @spec(CUE-354) An ambience cue after the pause still cancels it, because an integrated recording includes ambience.

## Notes

Found in the review of pull request #66, which implements the changes up to 0153. This change needs `final-pause` from that queue.

`closingPause` in `project/final_pause.go` stops at the first cue that isn't a pause. A prototype skipped cues of kind `music` in that loop. CUE-164 keeps music out of the integrated recording. CUE-354 names ambience to match what `check` already does.

The fixtures ask for a 3,000 ms pause and use a take with background sound, 3,000 ms after the last word and a confirmed mark on the last line.

| Cues after the last line | Before | Prototype |
|---|---|---|
| Pause, music | no `final_pause` | `met`, from the mark |
| Music, pause | `unclear` | `met`, from the mark |
| Pause, music, 1,000 ms pause | `unclear`, 1,000 ms requested | `met`, 4,000 ms requested |
| Pause, ambience | no `final_pause` | no `final_pause` |
## Provenance

- evals 2026-12-31T03:49:07.958225437Z agent=manual fireweed=0.3.2 playbook=8166530e0229b7590dd653f9fa89410297de4d1dc86a99a4be123a7c6c8208a6 tests=1891 failing=6 passing=1885
- audit 2026-12-31T03:49:14.73985607Z agent=manual fireweed=0.3.2 playbook=d07165ee60a1dfc33c7fb7539847425d0d782bf03907a858ad0efd72bb5ac5e3 tests=0 failing=0 passing=0
- impl 2026-12-31T03:53:53.163756092Z agent=manual fireweed=0.3.2 playbook=207a5c2f00b27912675d61410b96197c1266336521f13d85cf071b47c901ffad tests=1891 failing=0 passing=1891

## Audit

No findings; checked CUE-354, CUE-380
