---
module: audio
phase: applied
run: 20261227T044857-96685518a84b7264068c8fea
---

## Motivation

Dialogue must keep the sound of the original recording when Cue converts it to the 48 kHz working format. The current conversion draws straight lines between samples. In a 24 kHz recording, an 8 kHz tone loses 2.5 dB and gains a false tone at 16 kHz only 12 dB below the original level. That dulls voices and adds a metallic edge to "s" sounds.

SYSTEM.md allows further modules. Sample-rate conversion has a small interface and needs no project, catalog or command, so it starts the `audio` module.

## Interface

The `audio` package converts one channel between two sample rates. The caller gives the source rate, the output rate, the source frame count and the range of output frames it wants, and supplies source samples by frame position. Samples are floating point. The package reads no files and keeps no state between calls that changes a result.

## Added

### AUD-001
Converting F frames from rate A to rate B MUST produce F x B / A frames, rounded up. Output frame k represents the source at time k / B, so a sound keeps its position.

### AUD-002
Tones up to 90% of half the lower rate MUST keep their level within 0.5 dB.

### AUD-003
When converting to a higher rate, false tones from a tone up to 90% of half the source rate MUST be at least 80 dB below it. When converting to a lower rate, a tone at least 10% above half the output rate MUST come out at least 80 dB below its original level.

### AUD-004
Any requested output range MUST equal the same frames of the full conversion exactly, whatever ranges were requested before.

### AUD-005
The signal before the first source frame and after the last MUST be treated as holding that frame's value. A constant signal stays constant to both ends.

### AUD-006
When the two rates are equal, output samples MUST equal the source samples exactly.

### AUD-007
A rate or frame count that isn't positive, or a range outside the output, MUST return an error and no samples.

## Modified

## Removed

## Decisions

Output ranges use half-open frame indices. An empty range at any position through the output frame count returns zero samples.

The caller fills blocks identified by absolute source frame index, and each requested block is within the source frame count. A block read error ends the conversion and returns no samples.

A conversion whose rounded frame count exceeds int64 returns an error. A nonempty range with a nil reader returns an error.

## Notes

A scratch version met these limits with a windowed sinc filter: 32 zero crossings on each side, a Kaiser window with beta 10 and a cutoff at 96% of half the lower rate. It lost 0.16 dB at 90%, and rejected tones 10% above the limit by more than 110 dB.

Speed matters, because one caller runs inside a 5-second script limit. A plain loop over a precomputed 68-value filter converted five minutes of one channel from 24 to 48 kHz in 0.23 s. A version that made a function call for every sample added about 8 s to a five-minute stereo scene. Let the caller supply samples in blocks.

Unusual rates such as 47,999 Hz need a different filter for almost every output frame. Limit the memory used for filters by interpolating between a fixed number of them.

Fail-first verification compiled and ran `go test -count=1 -v ./packages/audio/...` with CGO and module downloads disabled. The stub reported zero output frames, returned no samples for valid requests, and accepted invalid parameters and ranges. Each of AUD-001 through AUD-007 failed, including both AUD-003 evals. The spectrum checks use synthetic tones generated in the evals and measure an interior window to exclude edge transients.

`fireweed verify band-limited-resampling` passed in the evals phase. It reported B03 for the ratio of eval code to the temporary stub. Implementation can replace `packages/audio/internal/resample/stub.go` and add files in that disposable package for both frame counting and range conversion. The retained `packages/audio/api.go` delegates both operations there.

`fireweed verify band-limited-resampling` passed in the implementation phase with CGO and module downloads disabled. All 49 audio eval cases passed. Additional offline checks covered frame counts near the int64 limit, read errors, held edges for wide filters, and exact agreement across split ranges at large frame indices.

With synthetic input, downsampling 48, 192, and 384 kHz to 8 kHz changed a 3.6 kHz tone by about −0.15 dB and attenuated a 4.4 kHz tone by at least 131 dB. A five-minute mono conversion to 48 kHz took 0.84 s from 24 kHz and 1.50 s from 47,999 Hz on the verification machine.
## Audit

No findings; checked AUD-001, AUD-002, AUD-003, AUD-004, AUD-005, AUD-006, AUD-007
## Provenance

- evals 2026-12-27T04:54:03.543423Z agent=sh fireweed=0.3.1 playbook=5e05bacdae954379b468564c11429c5532016e26a7afbcd418f9bdb9441e151c tests=49 failing=49 passing=0
- audit 2026-12-27T04:54:30.065951Z agent=sh fireweed=0.3.1 playbook=af82dfbbb21a41a13c693f48de95ff7540e3b1a20f18c8f6a1a65e0106b7dc96 tests=0 failing=0 passing=0
- impl 2026-12-27T04:59:40.123774Z agent=sh fireweed=0.3.1 playbook=5f856d6bcab308b9ff1a8a7c03b9d2547744112aba81dd30dea8f61ec8062b03 tests=49 failing=0 passing=49

