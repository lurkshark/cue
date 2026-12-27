---
module: audio
phase: applied
run: 20261227T093404-dd0b60e9b1231626ca7b610d
---

## Motivation

A director waiting for a master pays for a complete loudness report on every trial gain, even when only integrated loudness and compliance with a peak ceiling are needed. Repeated measurements can exhaust the hosted deadline.

## Interface

Add a streaming trial meter to the audio facade for 48 kHz stereo blocks. It takes an optional finite dBTP ceiling. Its result gives integrated LUFS and a boolean indicating whether the peak exceeds that ceiling. With no ceiling the boolean is false. Keep LoudnessMeter unchanged for full reports.

## Added

### AUD-023
The trial meter MUST return the same integrated loudness, including absence, as LoudnessMeter for the same frames. It MUST report excess exactly when a ceiling and a measured true peak are both present and the peak is strictly above that ceiling. Results MUST be independent of block boundaries.

## Modified

## Removed

## Decisions

- `audio.NewLoudnessTrialMeter` takes a `*float64` ceiling in dBTP and returns an error for nonfinite values. `Add` consumes consecutive stereo blocks and allows the caller to reuse the block storage when it returns.
- `Result` reports `IntegratedLUFS` as nil when absent and returns `PeakExceedsCeiling` as a boolean. Repeated reads describe the supplied prefix and leave the meter open for more blocks.

## Notes

Test through the audio facade against full measurements, including silence, short input, exact equality, intersample peaks across blocks, final gaps and repeated result reads. Reuse existing gating and interpolation. Keep storage bounded apart from gate history. Skip peak work without a ceiling or after a known excess. For groups safely below the ceiling, a conservative bound on samples including the interpolation halo can avoid expensive convolution. See the limiter's group checks. Retain exact results near the threshold.

- Fail-first evidence for AUD-023. `CGO_ENABLED=0 GOPROXY=off GOCACHE=/tmp/cue-trial-go-cache go test ./packages/audio/... -run '^Test_AUD_023_' -count=1 -v` compiled and ran. The stub returned absent integrated loudness for a complete window and varying-level programs. It missed a right-channel peak spanning a block boundary and the peak in a stream's final gap. It also accepted nonfinite ceilings.
- `fireweed verify loudness-trials` passed in the evals phase. The prior audio evals passed with `-skip '^Test_AUD_023_'`. `go vet ./packages/audio/...` and `git diff --check` passed.
- Implement the trial in the disposable `packages/audio/internal/loudness/trial_stub.go` or replace that file in the same package. The package can share gating in `meter.go` and use `packages/audio/internal/truepeak/truepeak.go` for existing interpolation.
- Implementation passed `CGO_ENABLED=0 GOPROXY=off GOCACHE=/tmp/cue-trial-go-cache fireweed verify loudness-trials`, including all 141 audio cases and the dependent Cue evals. The boundary hook reported case-count warnings for existing Cue IDs. `go vet ./packages/audio/...` and `git diff --check` passed.
- A temporary facade check matched full-meter peak comparisons across interpolation group boundaries and at adjacent dBTP values, including subnormal samples. On a local 12-second quiet stereo fixture, the trial with a ceiling took about 7 ms versus 331 ms for the full report.
## Provenance

- evals 2026-12-27T09:39:41.351659Z agent=sh fireweed=0.3.1 playbook=5e05bacdae954379b468564c11429c5532016e26a7afbcd418f9bdb9441e151c tests=141 failing=12 passing=129
- audit 2026-12-27T09:40:10.418952Z agent=sh fireweed=0.3.1 playbook=af82dfbbb21a41a13c693f48de95ff7540e3b1a20f18c8f6a1a65e0106b7dc96 tests=0 failing=0 passing=0
- impl 2026-12-27T09:49:15.955206Z agent=sh fireweed=0.3.1 playbook=5f856d6bcab308b9ff1a8a7c03b9d2547744112aba81dd30dea8f61ec8062b03 tests=1723 failing=0 passing=1723

## Audit

No findings; checked AUD-023
