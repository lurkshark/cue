---
module: cue
phase: applied
run: 20261227T033635-16d212b20f9ff566f29a93a7
---

## Motivation

An agent must get an answer from every script it runs. Today `cue eval` and `cue run` limit steps, time, result size and audio, but not memory. The single line `x = [0] * ((1 << 30) - 1)` ends Cue with a Go crash, exit status 2 and nothing on stdout, so the agent can't tell what to fix. Smaller scripts can take several gigabytes from the director's computer and then succeed.

## Interface

`cue api limits` reports `memory_bytes`, 536870912 (512 MiB) by default. `CUE_HOST_LIMITS` can lower it like the other limits. It covers everything a script holds at one time, including its working audio.

## Added

### CUE-225
When a script or expression holds more than `memory_bytes`, Cue MUST stop it, return `LIMIT_EXCEEDED` naming `memory_bytes` as one JSON object, and commit nothing. This applies to every command that runs a script, including saved and built-in recipes.

### CUE-226
The memory limit MUST also stop one operation that asks for more than the computer can supply, such as repeating a list, expanding a range or replacing text. Cue MUST NOT end with a crash or an empty response.

### CUE-227
Memory that a script no longer uses MUST NOT count toward `memory_bytes`. A loop that builds and drops a large value many times succeeds if each value fits.

## Modified

## Removed

## Decisions

## Notes

CUE-074 already covers the other limits and stays as written.

Two approaches were tried on a scratch copy with a 16 GB computer:

- Checking the heap from the Starlark step callback works for scripts with many small steps. It can't interrupt one long operation.
- Running the script in its own goroutine while the caller checks the heap every millisecond stopped a repeated list, a large `replace` and a large `sorted(range(...))` within 20 ms. A doubling string took 2.6 s to reach the trial's 2 GB cutoff. A runaway operation can't be canceled, so the caller has to report the error and exit without waiting for it. The abandoned goroutine must not be able to reach a commit.

Neither approach survives one allocation larger than the computer's memory, such as `list(range(1 << 30))`. Go ends the process at once. That case needs a size check before the operation, or a child process whose failure the parent reports.

Lower `memory_bytes` in evals so they stay small. The large single operations are safe to run at any limit once the change works, but they crash the test process before it does, so run them in a child process.

A single long operation that passes `time_ms` is a separate problem and isn't part of this change.

### Evals fail-first evidence

Ran `CGO_ENABLED=0 go test ./packages/cue/evals -run '^Test_CUE_(225|226|227)_' -count=1 -v` against the current implementation. The tests compiled and reproduced the following failures.

- CUE-225. `api limits` omitted `memory_bytes` with and without an override. Over-budget evals and stdin, file, registered, and built-in runs succeeded. Text and working audio fit separately and also succeeded together despite exceeding the shared cap. Apply, save, and propose published successful receipts after crossing the cap.
- CUE-226. List repetition, range expansion, and text replacement succeeded over the cap. The child process asked to materialize a range larger than its address space exited with status 2 and empty stdout after a Go slice-capacity panic.
- CUE-227. The loops that dropped text or working audio succeeded. Retaining the same text chunks also succeeded, so the live-versus-discarded check failed.

The full Cue module run passed all 523 existing top-level tests and failed only the eight new top-level memory tests. `go vet ./packages/cue/...` passed with CGO disabled.

Implementation can use `packages/cue/internal/hosted/limits.go` for limit configuration, `packages/cue/internal/hosted/execute.go` and `packages/cue/internal/hosted/audio.go` for execution and working audio, and `packages/cue/internal/entry/hosted.go` for the diagnostic and the boundary before publication. These files are implementation-writable, and the existing public entry points require no stubs.

### Implementation

Cue checks heap growth from the start of hosted execution and collects unreachable values when a check would cross the limit. Interpreter checkpoints and allocation checks use the same budget as working audio. Size checks run before the large operations, and execution returns through the existing error path before publication.

The heap measurement uses the Go process baseline. If an embedding application runs other allocation-heavy work in that process during `RunWith`, that work can affect the measurement.

The focused CUE-225 through CUE-227 evals passed. Full `fireweed verify script-memory-limit` and `go vet ./packages/cue/...` passed with CGO disabled. Built-binary checks also covered enormous ranges passed to sorting, zip and a sort key, text formatting and representation, augmented repetition, and a compiled string literal larger than a lowered limit.

## Audit

No findings; checked CUE-225, CUE-226, CUE-227
## Provenance

- evals 2026-12-27T03:46:04.164073Z agent=sh fireweed=0.3.1 playbook=5e05bacdae954379b468564c11429c5532016e26a7afbcd418f9bdb9441e151c tests=1468 failing=20 passing=1448
- audit 2026-12-27T03:46:30.73026Z agent=sh fireweed=0.3.1 playbook=af82dfbbb21a41a13c693f48de95ff7540e3b1a20f18c8f6a1a65e0106b7dc96 tests=0 failing=0 passing=0
- impl 2026-12-27T04:04:01.250362Z agent=sh fireweed=0.3.1 playbook=5f856d6bcab308b9ff1a8a7c03b9d2547744112aba81dd30dea8f61ec8062b03 tests=1468 failing=0 passing=1468

