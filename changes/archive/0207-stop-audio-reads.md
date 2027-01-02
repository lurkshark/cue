---
fixes:
    - MIX-008
module: mix
phase: applied
run: 20270102T002301-cc7dbe9705031f72729f1481
---

## Motivation

An agent that cancels a slow measurement, or whose script runs out of time, expects the work to stop. Today only mastering and loudness measurement can be stopped. Analysis, sample search and plain reads continue to the end, and generated silence isn't counted by any budget because nothing is decoded.

## Interface

`ReadOptions` gains a `Context`, and `WorkOptions` uses that one in place of its own. Every function that reads audio takes it: `Analyze`, `SearchSound`, `SpeechIntervals`, `ReadMix`, `Stems`, `WriteWAV`, `WriteListeningWAV`, `Check`, `Measure` and `Master`. `Stems` and any other operation with its own options type pass it through. A nil `Context` never cancels.

A value can use another value as input many times. When a read would need more working memory than the package allows, it returns an error that matches `mix.ErrTooComplex`.

## Added

### MIX-038
Every operation that reads audio MUST stop within a second of being canceled and return the cancellation. This includes generated silence, repeated material and work after decoding.

### MIX-039
A read that can't stay below 64 MiB, for instance because a value was mixed with itself many times, MUST fail before it produces a sample, with an error the caller can recognize. Finding this out never takes more than a second.

## Modified

## Removed

## Decisions

- @spec(MIX-038) Cancellation is part of the read options, so an operation added later can be stopped in the same way.

## Notes

`analyzeSignal` in `packages/mix/internal/playback/analysis.go` and the scan in `sound_search.go` loop without checking anything. `BeforeDecode` is called only for source frames, so a value made of silence never reaches it.

At `395386e`, analyzing a very long `Silence` ran for 35 seconds. The size of the work doubles with each step that places a value on itself with `Mix`, and 18 to 30 steps are enough to use far more than the 64 MiB that MIX-008 allows. Creating such a value is cheap and stays allowed by MIX-010.

Update the callers in `packages/cue` for the moved field without changing their behavior. The script limits in Cue are a separate change.

Fail-first evals returned success after cancellation for the public read operations, including cancellation during a silence write, during overload reporting on repeated material, and during source reads for analysis and search (MIX-038). A 12-level repeated mix held about 98 MiB of read heap above baseline (MIX-008) and filled the destination with samples (MIX-039). A short range outside that material read successfully.

The evals set the new public option fields by reflection so they compile against the baseline. Missing fields are reported as test failures. Implementation can add the fields in `internal/playback/types.go` and `internal/playback/mix.go`, move the legacy context from `internal/playback/master.go`, and wire cancellation and memory accounting through `internal/playback`. The `ErrTooComplex` declaration is in the disposable `internal/playback/read_safety_stub.go` file.

The implementation checks cancellation while planning, verifying sources, reading samples and processing the results. Preflight charges the reader buffers and overlapping tracks for the selected range. Repeated placements outside that range do not contribute to its buffer estimate. A read rejected for complexity leaves the caller's sample buffer and WAV writer untouched.

The legacy keyed `WorkOptions.Context` field is a deprecated compatibility fallback for existing Cue callers. When both fields are provided, `ReadOptions.Context` takes precedence. All internal reads use the shared options. Fireweed limits the implementation phase to `packages/mix`, so Cue callers can migrate in their own phase.

The focused MIX-008, MIX-038 and MIX-039 evals passed, as did `fireweed verify --quick`. All Go packages compiled with CGO disabled and both provider keys unset. A standalone probe rejected a 30-level repeated mix in under 10 ms, before reopening the source or writing to the destination. The same probe observed the 25 ms deadline during analysis of generated silence.

## Provenance

- evals 2027-01-02T00:31:14.496032214Z agent=codex-gpt-6-2-sol-high delivery=host fireweed=0.3.2 playbook=8166530e0229b7590dd653f9fa89410297de4d1dc86a99a4be123a7c6c8208a6 tests=222 failing=22 passing=200
- audit 2027-01-02T00:31:44.481476848Z agent=codex-gpt-6-3-astra-high delivery=host fireweed=0.3.2 playbook=d07165ee60a1dfc33c7fb7539847425d0d782bf03907a858ad0efd72bb5ac5e3 tests=0 failing=0 passing=0
- impl 2027-01-02T00:44:10.50773444Z agent=codex-gpt-6-2-sol-high delivery=host fireweed=0.3.2 playbook=207a5c2f00b27912675d61410b96197c1266336521f13d85cf071b47c901ffad tests=1435 failing=0 passing=1435

## Audit

No findings; checked MIX-038, MIX-039, MIX-008
