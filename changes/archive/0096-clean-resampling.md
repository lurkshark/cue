---
module: cue
phase: applied
run: 20261227T045941-528b45278fee71ee912cca03
set:
    depends_on:
        - audio
---

## Motivation

Dialogue must sound like the recording the director chose. Cue converts 24 kHz and 44.1 kHz recordings to 48 kHz with straight lines between samples. An 8 kHz tone in a 24 kHz recording loses 2.5 dB and gains a false tone at 16 kHz only 12 dB below its original level. The compact 16 kHz clips an agent listens to have the opposite problem: a 10 kHz tone is heard as a 6 kHz tone, so the agent can report a defect that isn't in the recording.

## Interface

Commands and result fields stay the same. Audio made from sources at other rates gets new digests.

## Added

### CUE-234
Playback, mixes and renders of a source at another rate MUST keep tones up to 90% of half the lower rate within 0.5 dB, and MUST keep false tones at least 70 dB below a tone recorded at half of full scale.

### CUE-235
In compact 16 kHz playback, a tone at 9 kHz or higher in the source MUST be at least 70 dB below its original level.

### CUE-236
When conversion pushes a loud sample past the PCM16 range, Cue MUST use the nearest value in range. The sample never wraps to the opposite sign.

## Modified

## Removed

## Decisions

## Notes

Needs the change that adds sample-rate conversion to the `audio` module, and the one that corrects the CUE-047, CUE-050 and CUE-067 evals. A scratch copy with this conversion passed every other existing eval.

Use one conversion for all callers: working audio, compact playback, `render --lines`, sound search and voice references. Frame counts, excerpt positions and the rule that a clip equals the same part of the full render don't change.

Raise `programDryRendererVersion` so cached chapters aren't reused. Projects made before this change don't need to keep working, so a cold check of an older delivery may report `COLD_MISMATCH`.

Convert mono once and copy it to both channels. `set_layers` on a five-minute scene took 11.8 s when each channel was converted separately with a function call per sample, against a 5-second script limit.

Fail-first verification ran offline with `CGO_ENABLED=0 go test ./packages/cue/evals -run '^Test_CUE_23[456]_' -count=1 -v`. All three assigned IDs compiled and failed on audio behavior.

- CUE-234. Stereo playback and the compiled voice reference attenuated the 8 kHz input by 2.50 dB and introduced a 16 kHz tone at −12.04 dB relative to input. The 44.1 kHz master attenuated its 19.8 kHz tone by 6.20 dB. `render --lines` attenuated 10.8 kHz by 2.38 dB and left 14 kHz alias energy at −4.31 dB. Cross-rate sound search returned zero candidates for the matching sweep.
- CUE-235. Compact playback left 9 kHz and 10 kHz input tones at −4.61 dB and −5.92 dB relative to input, respectively.
- CUE-236. Stereo and compact playback returned intersample peaks of ±26000 where the expected PCM16 limits were 32767 and −32768. The `audio` module's public resampler independently produced both overshoots before quantization in the same fixture.

The existing offline suite passed with `CGO_ENABLED=0 go test ./... -skip '^Test_CUE_23[456]_' -count=1` using a writable temporary Go build cache. A separate fixture check through the public `audio` resampler recovered the matching sweep at 137 ms with a score above 0.99.

The existing implementation files are writable in the next phase. `packages/cue/internal/media/listen.go` contains the old conversion and PCM16 encoding for CUE-234 through CUE-236. `audio_value.go`, `line_mix.go`, `sound_search.go`, and `reference.go` in the same directory contain the working-audio, line render, sound-search, and voice reference paths. `packages/cue/internal/project/program_cache.go` holds the dry renderer version.

The implementation converts bounded ranges through the `audio` module and duplicates converted mono samples when encoding stereo. Both dry chapter and compact review caches use new versions. Line rendering limits conversion overshoots before gain and crossfades and still checks the resulting mix for overload.

The CUE-234 through CUE-236 evals, the `audio` module evals, and `fireweed verify clean-resampling` passed with CGO and module downloads disabled. A temporary Go overlay extended the layered `set_layers` fixture to five minutes. The commit completed under the default script limit and its master digest matched the independently rendered master stem.

## Provenance

- evals 2026-12-27T05:08:35.022178Z agent=sh fireweed=0.3.1 playbook=5e05bacdae954379b468564c11429c5532016e26a7afbcd418f9bdb9441e151c tests=1505 failing=16 passing=1489
- audit 2026-12-27T05:09:08.571609Z agent=sh fireweed=0.3.1 playbook=af82dfbbb21a41a13c693f48de95ff7540e3b1a20f18c8f6a1a65e0106b7dc96 tests=0 failing=0 passing=0
- impl 2026-12-27T05:17:19.468659Z agent=sh fireweed=0.3.1 playbook=5f856d6bcab308b9ff1a8a7c03b9d2547744112aba81dd30dea8f61ec8062b03 tests=1505 failing=0 passing=1505

## Audit

No findings; checked CUE-234, CUE-235, CUE-236
