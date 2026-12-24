---
module: cue
phase: applied
run: 20261222T120721-55bd60545d858a1563c99b95
---

## Motivation

A fresh director needs both full coverage and efficient searches for stray endings or effects.

## Interface

cue windows FILE|REF [--endings|--events|--tones|--attacks|--sound SAMPLE]; cue listen --batch -.

Use the retained cue.Run or cue.RunWith boundary. See cue-design.md §§ 5, 7.

## Added

### CUE-050
Return a valid batch plan covering long recordings with overlap and no uncovered tail. Focus modes MUST instead return labeled candidate ranges with surrounding audio, absolute offsets and counts. Endings include the final speech island. Silence has no invented events.

### CUE-051
A supplied sample MUST find repeated occurrences even with different levels, report ranked scores, suppress duplicate nearby peaks and identify weak results as uncertain. Reject silent samples. Do not turn a similarity match into a placement or decision.

## Modified

## Removed

## Decisions

- The default receipt exposes a `plan` array in the existing batch entry format, ready to pass on stdin to `cue listen --batch -`. Receipts identify the target by its byte `digest` and include `ref` and the current project identity when the target is a retained take.

- A focus receipt reports `candidates` and their `count`. Each candidate has a distinct `label`, absolute half-open `start_ms` and `end_ms` in the target clock, and `listen_args` for a compact `cue listen` excerpt padded on both sides where the source permits.

- Sound candidates add a finite `score` and boolean `uncertain` in descending score order, with `guidance` to audition the candidates. A silent sample returns `SILENT_AUDIO` with the sample path in `error.subject`.

- Coverage uses windows of up to 20 seconds with 2 seconds of overlap. Focus playback requests 350 ms on each side of the candidate, clipped at the recording boundaries.

- Event candidates use audible runs with gaps of up to 30 ms bridged. Ending candidates bridge up to 150 ms between active blocks, show up to 450 ms of the end of each sustained run, and retain the final run even if it is brief.

- Sound search ranks absolute normalized waveform correlations in the target sample clock, using the stronger sample channel and the best correlation across target channels. It offers scores of at least 0.35, marks scores below 0.80 and constant templates uncertain, and suppresses lower-scoring peaks within half the sample length or 1 ms, whichever is longer.

## Notes

- The focused Go run compiled and reached the public facade. CUE-050 failed when the current dispatcher returned `USAGE` for a coverage plan and focus queries. CUE-051 failed with the same response for a valid repeated-sample search and a silent sample.

- The Go suite passed with CUE-050 and CUE-051 excluded. `fireweed verify listening-windows` passed in the evals phase with the existing case-count warnings for CUE-005, CUE-013, and CUE-018. Verification used `CGO_ENABLED=0`, `GOPROXY=off`, and a temporary Go build cache.

- The retained public facade compiles without a stub. Dispatch and help are implementation-writable in `packages/cue/internal/entry/run.go` and `help.go`. Plan construction and candidate receipts can live in a new disposable file under `packages/cue/internal/entry/`. The media analysis and sample matcher can live under `packages/cue/internal/media/`, using the retained-take resolver in `packages/cue/internal/project/reel_sources.go`.

- Focused Go evals passed for CUE-048 through CUE-051. An offline CLI smoke test found three scaled copies of a 22.05 kHz mono sample across both channels of a 44.1 kHz stereo recording, including a polarity inversion and a match ending at fractional EOF. The same recording's coverage plan played through batch stdin.

- Full `fireweed verify listening-windows` passed in implementation with `CGO_ENABLED=0` and `GOPROXY=off`. The existing case-count warnings for CUE-005, CUE-013, and CUE-018 remain.
## Audit

No findings; checked CUE-050, CUE-051
## Provenance

- evals 2026-12-22T12:13:23.565776Z agent=codex fireweed=0.3.1 playbook=5e05bacdae954379b468564c11429c5532016e26a7afbcd418f9bdb9441e151c tests=312 failing=14 passing=295
- audit 2026-12-22T12:13:47.952227Z agent=codex fireweed=0.3.1 playbook=af82dfbbb21a41a13c693f48de95ff7540e3b1a20f18c8f6a1a65e0106b7dc96 tests=0 failing=0 passing=0
- impl 2026-12-22T12:19:55.407415Z agent=codex fireweed=0.3.1 playbook=5f856d6bcab308b9ff1a8a7c03b9d2547744112aba81dd30dea8f61ec8062b03 tests=312 failing=0 passing=309

