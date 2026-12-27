---
module: cue
phase: applied
run: 20261227T053457-b33701821777828a59a425f0
set:
    depends_on:
        - audio
---

## Motivation

A director must be able to see that a chapter is too quiet or that a master will distort. The design promises explicit loudness settings for delivery, and Cue has no loudness measurement at all. Scenes at -30.8 and -20.2 LUFS assemble without any sign of the difference.

## Interface

`cue check program` and `cue render program` add a `loudness` object to the program manifest and to each of its chapters:

- `integrated_lufs`, `max_momentary_lufs` and `max_short_term_lufs`
- `range_lu`
- `true_peak_dbtp`

A value the audio is too short or too quiet to support is null. Existing peak fields stay.

## Added

### CUE-237
Program checks and renders MUST report `loudness` for the finished stereo master, after gain, and for each chapter's part of that master. Check and render report the same values for the same inputs and settings.

### CUE-238
A render that reuses saved audio MUST report the same `loudness` as one that bypasses the cache.

### CUE-239
Loudness values MUST NOT block a check, render or publication, and MUST NOT change the audio.

## Modified

## Removed

## Decisions

`cue check program` accepts the same optional plan, gain and sample peak ceiling as `cue render program`. Its next action carries those arguments into render.

Loudness is saved with the render and excluded from artifact and delivery identities, so measuring an existing master does not create a second delivery for it.

## Notes

Needs the change that adds loudness measurement to the `audio` module.

Round the reported values to 0.1 so that manifests stay the same across processors.

Measure while the master is being written instead of reading it again. Keep each chapter's values with its cached audio only if they are measured after gain, because a gain change moves them.

Fail-first verification ran with `CGO_ENABLED=0 GOCACHE=/tmp/cue-0098-go-build go test ./packages/cue/evals -run '^Test_CUE_(237|238|239)_' -count=1 -v`.

- CUE-237 failed because checks and renders omit the master and chapter `loudness` objects. `check program` also returned `SCENE_NOT_FOUND`. The eval compares both check routes at default settings with the render and compares rendered values with measurements of the actual post-gain PCM, including chapter overlap, quiet audio, and a program-only tail.
- CUE-238 confirmed dry cache hits after a gain change and dry misses on bypass. It failed because the bypass render omitted the master and chapter `loudness` objects that both paths must report.
- CUE-239 failed because the short intersample-peak fixture has no advisory report in the check or render. The check, render, byte-preserving exports, and publication themselves succeeded.

The existing Cue and audio evals passed with `CGO_ENABLED=0 GOCACHE=/tmp/cue-0098-go-build go test ./packages/cue/evals ./packages/audio/evals -skip '^Test_CUE_(237|238|239)_' -count=1`.

The check route and its help are implementation-writable in `packages/cue/internal/entry` through `run.go`, `program.go`, and `help.go`. The manifest and shared PCM stream are implementation-writable in `packages/cue/internal/project` through `program.go` and `program_artifact.go`. The spool receives audio from both cache paths, and `delivery.go` uses the saved manifest at publication.

The implementation meters final PCM16 during the existing master WAV write or digest pass. Each chapter meter consumes its exact master frame range. Focused verification passed for CUE-237 through CUE-239 and for manifest parity with an explicit plan, gain and ceiling. The explicit-settings check also verified that previewing leaves no saved render.

A compatibility check rendered and published a master with the previous implementation, then confirmed the same render reference, WAV digest and delivery reference with the loudness report present. The audio module evals passed with CGO disabled.

`CGO_ENABLED=0 GOCACHE=/tmp/cue-0098-go-build fireweed verify loudness-report` passed implementation verification. The boundary hook reported existing case-count warnings on six earlier requirements.

## Audit

No findings; checked CUE-237, CUE-238, CUE-239
## Provenance

- evals 2026-12-27T05:44:13.703386Z agent=sh fireweed=0.3.1 playbook=5e05bacdae954379b468564c11429c5532016e26a7afbcd418f9bdb9441e151c tests=1510 failing=5 passing=1505
- audit 2026-12-27T05:44:46.363452Z agent=sh fireweed=0.3.1 playbook=af82dfbbb21a41a13c693f48de95ff7540e3b1a20f18c8f6a1a65e0106b7dc96 tests=0 failing=0 passing=0
- impl 2026-12-27T05:56:19.195497Z agent=sh fireweed=0.3.1 playbook=5f856d6bcab308b9ff1a8a7c03b9d2547744112aba81dd30dea8f61ec8062b03 tests=1510 failing=0 passing=1510

