---
module: cue
---

## Motivation

An agent must get an answer from every script it runs. Today `cue eval` and `cue run` limit steps, time, result size and audio, but not memory. The single line `x = [0] * ((1 << 30) - 1)` ends Cue with a Go crash, exit status 2 and nothing on stdout, so the agent can't tell what to fix. Smaller scripts can take several gigabytes from the director's computer and then succeed.

## Interface

`cue api limits` reports `memory_bytes`, 536870912 (512 MiB) by default. `CUE_HOST_LIMITS` can lower it like the other limits. It covers everything a script holds at one time, including its working audio.

## Added

### new:script-memory
When a script or expression holds more than `memory_bytes`, Cue MUST stop it, return `LIMIT_EXCEEDED` naming `memory_bytes` as one JSON object, and commit nothing. This applies to every command that runs a script, including saved and built-in recipes.

### new:single-large-value
The memory limit MUST also stop one operation that asks for more than the computer can supply, such as repeating a list, expanding a range or replacing text. Cue MUST NOT end with a crash or an empty response.

### new:released-memory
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
