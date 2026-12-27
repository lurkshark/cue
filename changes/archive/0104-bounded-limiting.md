---
module: audio
phase: applied
run: 20261227T074750-584abba996448e2bf17f1c60
---

## Motivation

A director needs the same peak control on a complete program as on a short preview. Keeping every input sample, output sample and envelope in memory at once makes the limit depend on the duration of the program.

## Interface

Provide a streaming form of LimitTruePeak for 48 kHz stereo. The caller supplies consecutive blocks and receives completed output blocks during processing, then finishes the stream to receive its tail and maximum reduction. The caller may reuse input storage. Keep the existing complete-program API and its precision.

## Added

### AUD-022
For valid inputs the streaming limiter MUST emit the same stereo frames in the same order and report the same maximum reduction as LimitTruePeak, independently of input block boundaries. It MUST process with bounded working storage and emit audio before more than two seconds of input accumulate, without requiring the caller to retain consumed input. A failure from the output consumer MUST stop processing and reach the caller.

## Modified

## Removed

## Decisions

- `audio.NewTruePeakLimiter` takes the gain, ceiling, and a synchronous output callback. `Add` takes consecutive blocks, and `Finish` sends remaining frames through the same callback and returns the maximum reduction.
- Callback output blocks are valid for the duration of the callback. A callback error ends output for the stream and is returned by the `Add` or `Finish` call that encountered it.
- The constructor rejects a nil callback. Invalid samples and callback errors are terminal, and later calls return the same error.
- After a successful `Finish`, subsequent `Finish` calls return the recorded reduction and `Add` returns an error.

## Notes

The caller will process a PCM spool in small blocks. Include uneven block divisions, a peak near a block boundary, intersample limiting, and a below-ceiling case. Test bounded delay by observing actual output while feeding the stream. Keep the existing limiter contracts including transparency below the ceiling. Share processing between both APIs. Cue needs a fast path for common programs under its existing script deadline.

- Fail-first evidence for AUD-022. `CGO_ENABLED=0 GOPROXY=off go test ./packages/audio/... -run '^Test_AUD_022_' -count=1 -v` compiled and ran. The stub emitted zero frames after `Finish` for the 4,807-frame sample-peak program and reported zero reduction. For both long programs it left all 96,001 frames pending during `Add`. It never called the output consumer, so the sentinel error did not reach either caller.
- The storage eval measures live heap with the stream open after a four-second warmup and again after 24 more seconds. It reuses one input block and discards emitted frames.
- `fireweed verify bounded-limiting` accepted the fail-first evidence. The prior audio evals passed with `-skip '^Test_AUD_022_'`. `go vet ./packages/audio/...` and `git diff --check` passed.
- Implementation can replace `packages/audio/internal/limiter/stream_stub.go` for streaming state, output and error handling, and edit `packages/audio/internal/limiter/limiter.go` to share the processing with the batch API. Both paths are in the disposable zone.
- The batch API collects the same blocks the stream emits. Both use fixed hold and attack lookahead, plus a forward release that carries across blocks. The intersample attack stops where its tail rounds to unity gain.
- With 1,000-frame input blocks, a smoke probe observed the first callback by frame 21,000 and at most 20,848 pending frames after `Add`. Comparing with the previous batch implementation on three fixtures showed exact gain on the quiet program, a maximum absolute sample difference of about 1.11e-13 on the limited programs, and identical reported reduction.
- A long synthetic program near the bottom of the floating-point range exposed overs from rounding each interpolation tap. Scaling the interpolation window before convolution resolved those overs. The limited output also stayed below or at the ceiling in probes using quiet plateaus, periodic sequences, and random samples at very small levels.
- Full implementation verification passed with `fireweed verify bounded-limiting` under `CGO_ENABLED=0` and `GOPROXY=off`. The existing Cue eval-count warnings remained. `go vet ./packages/audio/...` and `git diff --check` passed.

## Audit

No findings; checked AUD-022
## Provenance

- evals 2026-12-27T07:53:26.175643Z agent=sh fireweed=0.3.1 playbook=5e05bacdae954379b468564c11429c5532016e26a7afbcd418f9bdb9441e151c tests=126 failing=14 passing=112
- audit 2026-12-27T07:53:59.493168Z agent=sh fireweed=0.3.1 playbook=af82dfbbb21a41a13c693f48de95ff7540e3b1a20f18c8f6a1a65e0106b7dc96 tests=0 failing=0 passing=0
- impl 2026-12-27T08:10:40.023662Z agent=sh fireweed=0.3.1 playbook=5f856d6bcab308b9ff1a8a7c03b9d2547744112aba81dd30dea8f61ec8062b03 tests=1678 failing=0 passing=1678

