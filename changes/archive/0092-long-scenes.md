---
module: cue
phase: applied
run: 20261227T040402-636de0a74ef9da6a9e22e90c
---

## Motivation

A director must be able to finish a scene of several minutes. Today a 60-second layered scene fails `cue render SCENE DRAFT --stems` and can't be committed with `set_layers`. At 120 seconds `cue mix-check` fails too. In a two-minute integrated scene, two one-second effects work two seconds apart and fail at opposite ends. The error says the scene exceeds the scratch memory limit, and the only way around it is to split the scene.

The limit adds up every buffer a mix has ever used, including buffers it has already released.

## Interface

The commands, drafts and results stay the same. The error for a mix that exceeds the limit stays for scenes that are still too large.

## Added

### CUE-228
For a five-minute layered scene with dialogue, looped and ducked ambience and an effect near each end, `mix-check`, `render`, `render --stems`, `master` and `render program` MUST succeed.

### CUE-229
A script MUST be able to commit a three-minute layered scene with `set_layers` under the default script limits. The committed mix MUST equal the `master` stem rendered from the same draft.

### CUE-230
In a three-minute integrated scene, two short placed sounds at opposite ends MUST mix in commands and scripts just as they do side by side. The distance between sounds doesn't decide whether a mix succeeds.

### CUE-231
Mixing a scene MUST count only the audio it holds at one time toward the 128 MiB scratch limit. A scene that still needs more returns the existing limit error and leaves no output.

## Modified

## Removed

## Decisions

## Notes

CUE-119 to CUE-124 still apply, so the output bytes for shorter scenes must not change.

With the limit raised and the code otherwise unchanged, a five-minute layered scene with 24 kHz mono dialogue used this much on a 4-core machine:

| Command | Time | Peak memory |
| --- | --- | --- |
| `mix-check` | 1.8 s | 420 MB |
| `render --stems` | 4.3 s | 641 MB |
| `set_layers` | 3.5 s | 698 MB |

Raising the limit alone isn't enough. Mix in fixed-size blocks and write stems to temporary files as they are produced. `mixPlacements` keeps a 16-byte sum for every frame between the first and last placement, which is why distance matters.

`set_layers` runs inside the 5-second script limit. That is why the script promise is three minutes and the command promise is five.

Generate the long recordings in the evals from a short repeating signal, and share one project between the cases.

### Evals fail-first evidence

`go test ./packages/cue/evals -run '^Test_CUE_228_LongScenes$' -count=1 -v` compiled and reproduced a scratch-limit failure for every assigned ID through the public command boundary.

- CUE-228. The five-minute `mix-check`, draft `render`, and `render --stems` returned `LIMIT_EXCEEDED`. The prerequisite `set_layers` failed under the hosted scratch limit, so the active `master` and `render program` checks could not run at full length.
- CUE-229. The three-minute `set_layers` apply returned `LIMIT_EXCEEDED` for `scratch_bytes` under default limits before the committed master could be compared with the draft stem.
- CUE-230. The side-by-side control passed the hosted render and apply, `mix-check`, program render, and exact playback windows. Moving only the second placement to the far end caused `SceneMix.render` to return `LIMIT_EXCEEDED` for `scratch_bytes`.
- CUE-231. Aligning six stems for a three-minute dialogue-only draft returned `LIMIT_EXCEEDED`. With a separate, lowered 1 MiB hosted limit, the full layered draft correctly returned the scratch diagnostic and left the project tree, revision, and outputs untouched.

All new paths passed using a temporary Go overlay with six- and ten-second fixtures. `CGO_ENABLED=0 GOPROXY=off fireweed verify long-scenes` accepted the fail-first results. Only the new long-scene cases failed in the full Cue suite. The existing B02 case-count warnings were for CUE-005, CUE-013, CUE-018, CUE-060, CUE-117, and CUE-209. `go vet ./packages/cue/evals` and `git diff --check` passed.

Implementation can use `packages/cue/internal/media/mix.go`, `dialogue_mix.go`, and `stems.go` for placement, dialogue, and stem processing. The command paths and artifact lifetimes are in `packages/cue/internal/project/layered_mix.go`, `mix.go`, `mix_artifact.go`, `program.go`, `layered_store.go`, and `placement_store.go`. Hosted staging and scratch accounting are in `packages/cue/internal/hosted/layered_mix.go`, `placements.go`, and `audio.go`. These files are implementation-writable, and the public entry points need no stubs.

### Implementation evidence

The long-scene evals passed at their full durations. The three-minute scripted commit and draft master stem had the same digest. The distant placements matched the expected samples in both playback windows, and the lowered 1 MiB scratch limit left the catalog and project files untouched. A temporary eval overlay also passed the five-minute workflow with a faded dialogue boundary.

A temporary comparison against the previous implementation produced identical WAV digests and peaks for a short integrated mix, a full-precision layered mix, and all six aligned stems. The fixture crossed block boundaries with looping, ducking, filters, panning, delayed returns, dialogue fades, and an integrated replacement.

Full `fireweed verify long-scenes` passed with the existing B02 case-count warnings. Go vet for media, project, and hosted code and `git diff --check` also passed.
## Audit

No findings; checked CUE-228, CUE-229, CUE-230, CUE-231
## Provenance

- evals 2026-12-27T04:12:49.383488Z agent=sh fireweed=0.3.1 playbook=5e05bacdae954379b468564c11429c5532016e26a7afbcd418f9bdb9441e151c tests=1481 failing=11 passing=1470
- audit 2026-12-27T04:13:20.382626Z agent=sh fireweed=0.3.1 playbook=af82dfbbb21a41a13c693f48de95ff7540e3b1a20f18c8f6a1a65e0106b7dc96 tests=0 failing=0 passing=0
- impl 2026-12-27T04:26:49.283525Z agent=sh fireweed=0.3.1 playbook=5f856d6bcab308b9ff1a8a7c03b9d2547744112aba81dd30dea8f61ec8062b03 tests=1481 failing=0 passing=1481

