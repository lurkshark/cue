---
audit_rounds: 1
module: audio
phase: applied
run: 20261227T051720-ceda8b1797277e04032c86d0
---

## Motivation

A director must know how loud a program will sound before delivering it. Cue reports only the highest sample value, which says little about loudness. Two scenes measured at -30.8 and -20.2 LUFS assemble with no sign that one is far quieter. The highest sample can also be misleading. A test tone within a -1 dBFS peak limit reaches about +2 dB between samples, which can distort when a player converts it.

## Interface

The `audio` package measures stereo audio at 48 kHz that the caller supplies in order, in blocks of any size. The result holds the integrated loudness, the highest momentary and short-term loudness, the loudness range and the true peak. A value the audio can't support is marked as absent, separately from any number.

## Added

### AUD-008
Integrated loudness MUST follow ITU-R BS.1770 with its absolute and relative gates. The synthesized stereo test signals in EBU Tech 3341 MUST measure within 0.1 LU of their stated values.

### AUD-009
The highest momentary loudness MUST use 400 ms windows and the highest short-term loudness 3-second windows, as EBU Tech 3341 defines them, within 0.1 LU.

### AUD-010
Loudness range MUST follow EBU Tech 3342. Its synthesized test signals MUST measure within 1 LU of their stated values.

### AUD-011
True peak MUST estimate the level between samples with at least four times oversampling. A tone whose highest point falls between samples MUST measure no more than 0.2 dB above or 0.4 dB below its real peak.

### AUD-012
Audio that is silent, below the absolute gate or shorter than a window MUST report the affected loudness values as absent. The true peak of silence is also absent.

### AUD-013
Results MUST NOT depend on how the audio is divided into blocks.

## Modified

## Removed

## Decisions

The zero-value `audio.LoudnessMeter` accepts blocks of left-right sample pairs through `Add` and exposes the measurements through `Result`. Each result field uses `nil` for absence and a pointer to a number for a measured value.

Loudness range samples complete 3-second windows from the supplied program every 100 ms. The meter uses the nearest ranked observations for the 10th and 95th percentiles as in EBU Tech 3342.

True peak uses 8× interpolation with zero padding at the input boundaries and measures from the first through the last supplied frame. `Result` leaves the stream open for further blocks.

## Notes

ffmpeg's `ebur128` filter gives an independent measurement while developing. Evals generate their signals and must not need ffmpeg.

Keep block energies instead of samples, so a long program needs little memory.

The evals synthesize the signals in Go from [EBU Tech 3341](https://tech.ebu.ch/docs/tech/tech3341.pdf), [EBU Tech 3342](https://tech.ebu.ch/docs/tech/tech3342.pdf), and the frequency response specified by [ITU-R BS.1770, Annex 1](https://www.itu.int/dms_pubrec/itu-r/rec/bs/R-REC-BS.1770-4-201510-S%21%21PDF-E.pdf#page=4). Additional signals exercise the absolute gate in isolation, incomplete windows, percentile limits, a quarter-frame peak, and equivalent block partitions.

With a writable temporary `GOCACHE`, `CGO_ENABLED=0 go test ./packages/audio/... -count=1` built successfully and failed at measurement assertions for AUD-008 through AUD-013. The resampling evals for AUD-001 through AUD-007 passed. `fireweed verify measure-loudness` accepted the fail-first run in the evals phase.

The temporary meter in `packages/audio/internal/loudness/meter.go` returns absent measurements. It is implementation-writable and can be replaced there for all six new requirements using the facade in `packages/audio/api.go`.

For the AUD-011 audit, the eval now checks an 18 kHz tone with its peak between points on the 3× grid. The fixture checks the analytic grid peaks, and a separate check with `audio.Resample` measured a 0.686 dB shortfall at 3× and a 0.001 dB excess at 4×. The existing 12 kHz fixture measured a 0.686 dB shortfall at 2×. `LoudnessMeter.Result` exposes the measured true peak, and the oversampling factor is internal.

`CGO_ENABLED=0 go test ./packages/audio/... -count=1` still fails at measurement assertions for AUD-008 through AUD-013, including an absent true peak for the new signal. `fireweed verify measure-loudness` passed in the evals phase.

The same module test command passed after implementation. A separate Go probe measured tapered tones from 50 Hz to 23.8 kHz within 0.01 dB of their analytic peaks and confirmed that reading the pending true peak during the stream left the final result unchanged. Full `fireweed verify measure-loudness` passed in the implementation phase with all 91 audio cases. The boundary hook reported case-count warnings in the cue module.

## Provenance

- evals 2026-12-27T05:23:52.730748Z agent=sh fireweed=0.3.1 playbook=5e05bacdae954379b468564c11429c5532016e26a7afbcd418f9bdb9441e151c tests=90 failing=36 passing=54
- audit 2026-12-27T05:24:28.971041Z agent=sh fireweed=0.3.1 playbook=af82dfbbb21a41a13c693f48de95ff7540e3b1a20f18c8f6a1a65e0106b7dc96 tests=0 failing=0 passing=0
- evals 2026-12-27T05:27:02.413749Z agent=sh fireweed=0.3.1 playbook=5e05bacdae954379b468564c11429c5532016e26a7afbcd418f9bdb9441e151c tests=91 failing=37 passing=54
- audit 2026-12-27T05:27:34.538399Z agent=sh fireweed=0.3.1 playbook=af82dfbbb21a41a13c693f48de95ff7540e3b1a20f18c8f6a1a65e0106b7dc96 tests=0 failing=0 passing=0
- impl 2026-12-27T05:34:56.54021Z agent=sh fireweed=0.3.1 playbook=5f856d6bcab308b9ff1a8a7c03b9d2547744112aba81dd30dea8f61ec8062b03 tests=1596 failing=0 passing=1596

## Audit

No findings; checked AUD-008, AUD-009, AUD-010, AUD-011, AUD-012, AUD-013
