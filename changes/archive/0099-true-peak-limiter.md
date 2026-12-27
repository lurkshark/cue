---
module: audio
phase: applied
run: 20261227T055620-b7ad1431c0d4d7535c10145b
---

## Motivation

A director must be able to deliver a program at a chosen loudness. Speech with a few loud peaks can't be raised to a usual podcast level such as -16 LUFS by gain alone, because the peaks pass full scale first. Something has to turn those peaks down briefly without changing the rest.

## Interface

The `audio` package applies a gain and a true peak ceiling to stereo audio at 48 kHz that the caller supplies in order, in blocks of any size. It returns the same number of frames and the largest reduction it made, in dB.

## Added

### AUD-014
After the requested gain, the true peak of the output MUST be at or below the ceiling, as this package measures it.

### AUD-015
Output MUST have the same frame count as the input, with every sound at its original position.

### AUD-016
Both channels MUST receive the same reduction at every frame, so sounds keep their place between left and right.

### AUD-017
More than 500 ms away from any peak above the ceiling, output MUST be within 0.1 dB of the requested gain. If no peak is above the ceiling, the output is exactly the input times the gain.

### AUD-018
A steady 100 Hz tone raised 6 dB above the ceiling MUST come out with less than 1% total harmonic distortion.

### AUD-019
The reported reduction MUST match the largest one applied within 0.1 dB, and is zero when nothing was reduced.

### AUD-020
Output and the reported reduction MUST NOT depend on how the audio is divided into blocks.

### AUD-021
A gain or ceiling that isn't finite, a ceiling above 0 dB, or a sample that isn't finite MUST return an error.

## Modified

## Removed

## Decisions

`audio.LimitTruePeak` accepts the ordered blocks of one program as variadic block arguments. It returns the complete output as one stereo frame slice, the maximum reduction in dB, and an error.

## Notes

This change follows the one that adds loudness measurement, and uses the same true peak estimate.

Look ahead a few milliseconds so the reduction starts before the peak. Aim slightly below the ceiling, because the caller rounds to PCM16 afterward.

Fail-first verification with `CGO_ENABLED=0 go test ./packages/audio/evals -count=1 -v` compiled the evals and passed all existing AUD-001–AUD-013 tests. At least one test for each of AUD-014–AUD-021 failed at runtime. AUD-014–AUD-020 received zero frames for valid nonempty input, and AUD-021 accepted invalid arguments. The focused new-eval run also failed for every assigned ID after adding the exact-ceiling case to AUD-017. The sandbox required a temporary `GOCACHE`.

`fireweed verify true-peak-limiter` passed the evals phase checks.

The public facade delegates all new behavior to `packages/audio/internal/limiter/limiter.go`. The implementation phase can replace the placeholder there.

The limiter shares the loudness meter's 8× interpolation kernel. A linked sample envelope looks ahead and holds through repeated peaks. The intersample envelope bounds the effect of gain changes across the interpolation taps. Both use a 0.999 ceiling multiplier when limiting to allow for PCM16 rounding.

`CGO_ENABLED=0 go test ./packages/audio/... -count=1` passed AUD-001–AUD-021 with a temporary `GOCACHE`. An offline stress check through the public API also passed 4,000 seeded randomized programs and finite gain, sample, and ceiling extremes.

`fireweed verify true-peak-limiter` passed the implementation checks with the same cache and CGO settings. The boundary hook reported existing Cue eval-count warnings.

## Provenance

- evals 2026-12-27T06:01:25.418628Z agent=sh fireweed=0.3.1 playbook=5e05bacdae954379b468564c11429c5532016e26a7afbcd418f9bdb9441e151c tests=110 failing=19 passing=91
- audit 2026-12-27T06:01:54.405236Z agent=sh fireweed=0.3.1 playbook=af82dfbbb21a41a13c693f48de95ff7540e3b1a20f18c8f6a1a65e0106b7dc96 tests=0 failing=0 passing=0
- impl 2026-12-27T06:15:24.584515Z agent=sh fireweed=0.3.1 playbook=5f856d6bcab308b9ff1a8a7c03b9d2547744112aba81dd30dea8f61ec8062b03 tests=1622 failing=0 passing=1622

## Audit

No findings; checked AUD-014, AUD-015, AUD-016, AUD-017, AUD-018, AUD-019, AUD-020, AUD-021
